package interconnect

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"SigxorVpn/internal/model"
	"SigxorVpn/internal/provision"
	"SigxorVpn/internal/settings"
	"SigxorVpn/internal/sshx"
	"SigxorVpn/internal/wg"
	"SigxorVpn/internal/winwg"
)

// StepEvent 是部署步骤的状态事件（推送到前端）。
type StepEvent struct {
	ServerID string `json:"serverId"`
	Step     string `json:"step"`
	State    string `json:"state"` // running | ok | failed | skipped
	Message  string `json:"message"`
	Log      string `json:"log"`
}

// ApplyResult 是单台服务器应用配置的结果。
type ApplyResult struct {
	ServerID string `json:"serverId"`
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Error    string `json:"error"`
}

// ApplyOptions 是应用/检查时传入的运行期凭据（未保存密码时使用）。
type ApplyOptions struct {
	Passwords map[string]string `json:"passwords"`
}

// Service 是组网配置与服务器操作的状态入口。
type Service struct {
	mu       sync.Mutex
	net      *model.Network
	statuses map[string]model.ServerStatus

	// 事件回调（由 app 层设置，转成 Wails 事件）
	OnStep     func(StepEvent)
	OnProgress func(percent float64, message string)
	OnStatus   func(model.ServerStatus)
	OnText     func(message string)
}

// NewService 只读导入旧版数据目录（文档\FNSoftware\SigxorQuickTrubo、%LOCALAPPDATA%\quicktrubo 与 文档\FNSoftware\quicktrubo），再加载组网配置。
func NewService() *Service {
	_ = settings.ImportLegacy()
	return &Service{
		net:      settings.LoadNetwork(),
		statuses: map[string]model.ServerStatus{},
	}
}

// Network 返回组网配置副本。
func (s *Service) Network() model.Network {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.net.Clone()
}

// Issues 返回当前校验结果。
func (s *Service) Issues() []model.ValidationIssue {
	nw := s.Network()
	return wg.Validate(&nw)
}

// Statuses 返回各服务器最近一次采集的运行态。
func (s *Service) Statuses() []model.ServerStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.ServerStatus, 0, len(s.net.Servers))
	for _, srv := range s.net.Servers {
		if st, ok := s.statuses[srv.ID]; ok {
			out = append(out, st)
		}
	}
	return out
}

func (s *Service) emitStep(ev StepEvent) {
	if s.OnStep != nil {
		s.OnStep(ev)
	}
}

func (s *Service) emitProgress(p float64, msg string) {
	if s.OnProgress != nil {
		s.OnProgress(p, msg)
	}
}

func (s *Service) emitText(msg string) {
	if s.OnText != nil {
		s.OnText(msg)
	}
}

// SaveNetworkMeta 保存组网名称与隧道网段。
func (s *Service) SaveNetworkMeta(name, tunnelCIDR string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(name) != "" {
		s.net.Name = strings.TrimSpace(name)
	}
	if strings.TrimSpace(tunnelCIDR) != "" {
		s.net.TunnelCIDR = strings.TrimSpace(tunnelCIDR)
	}
	return settings.SaveNetwork(s.net)
}

// SaveServer 新增或更新一台服务器：补齐 ID、密钥、隧道 IP，并落盘。
func (s *Service) SaveServer(draft model.Server) (model.Server, error) {
	draft.Name = strings.TrimSpace(draft.Name)
	draft.OS = strings.ToLower(strings.TrimSpace(draft.OS))
	if draft.Local {
		draft.OS = model.OSWindows
	}
	if draft.OS == "" {
		draft.OS = model.OSLinux
	}
	draft.SSHHost = strings.TrimSpace(draft.SSHHost)
	draft.SSHUser = strings.TrimSpace(draft.SSHUser)
	draft.SSHKeyPath = strings.TrimSpace(draft.SSHKeyPath)
	draft.PrivateKey = strings.TrimSpace(draft.PrivateKey)
	draft.PublicKey = strings.TrimSpace(draft.PublicKey)
	draft.PresharedKey = strings.TrimSpace(draft.PresharedKey)
	draft.TunnelIP = strings.TrimSpace(draft.TunnelIP)
	draft.LANInterface = strings.TrimSpace(draft.LANInterface)
	draft.ProbeIP = strings.TrimSpace(draft.ProbeIP)
	draft.LANs = normalizeLANs(draft.LANs)

	if draft.Name == "" {
		return draft, errors.New("请填写服务器名称")
	}
	if !draft.Role.Valid() {
		return draft, errors.New("角色必须是 Hub 或 Spoke")
	}
	if draft.OS != model.OSLinux && draft.OS != model.OSWindows {
		return draft, errors.New("节点系统必须是 linux 或 windows")
	}
	if !draft.Local {
		if draft.SSHHost == "" {
			return draft, errors.New("请填写 SSH 地址（公网 IP 或域名）")
		}
		if draft.SSHUser == "" {
			return draft, errors.New("请填写 SSH 用户名")
		}
	} else if draft.Role == model.RoleHub && draft.SSHHost == "" {
		return draft, errors.New("本机 Hub 需要填写公网地址（供 Spoke 与客户端连接）")
	}
	if draft.SSHPort <= 0 || draft.SSHPort > 65535 {
		draft.SSHPort = 22
	}
	if draft.WGPort <= 0 || draft.WGPort > 65535 {
		draft.WGPort = wg.DefaultWGPort
	}
	if draft.MTU <= 0 {
		draft.MTU = wg.DefaultMTU
	}

	// 密钥：缺失时生成；私钥被替换时重新推导公钥
	if draft.PrivateKey == "" {
		priv, pub, err := wg.GenerateKeyPair()
		if err != nil {
			return draft, err
		}
		draft.PrivateKey, draft.PublicKey = priv, pub
	} else {
		pub, err := wg.PublicKeyOf(draft.PrivateKey)
		if err != nil {
			return draft, err
		}
		draft.PublicKey = pub
	}
	if draft.Role == model.RoleSpoke && draft.PresharedKey == "" {
		psk, err := wg.GeneratePresharedKey()
		if err != nil {
			return draft, err
		}
		draft.PresharedKey = psk
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if draft.Local {
		for i := range s.net.Servers {
			if s.net.Servers[i].Local && s.net.Servers[i].ID != draft.ID {
				return draft, errors.New("组网中只能有一台本机节点")
			}
		}
	}

	if draft.ID == "" {
		draft.ID = model.NewUUID()
		s.net.Servers = append(s.net.Servers, draft)
	} else {
		found := false
		for i := range s.net.Servers {
			if s.net.Servers[i].ID == draft.ID {
				s.net.Servers[i] = draft
				found = true
				break
			}
		}
		if !found {
			s.net.Servers = append(s.net.Servers, draft)
		}
	}

	// 确保隧道 IP 已分配（仅当留空时）
	if err := wg.AutoAssign(s.net); err != nil {
		return draft, err
	}
	// 回读分配的 IP
	for i := range s.net.Servers {
		if s.net.Servers[i].ID == draft.ID {
			draft = s.net.Servers[i]
		}
	}
	if err := settings.SaveNetwork(s.net); err != nil {
		return draft, err
	}
	return draft, nil
}

// DeleteServer 删除一台服务器。
func (s *Service) DeleteServer(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.net.Servers {
		if s.net.Servers[i].ID == id {
			s.net.Servers = append(s.net.Servers[:i], s.net.Servers[i+1:]...)
			delete(s.statuses, id)
			return settings.SaveNetwork(s.net)
		}
	}
	return errors.New("服务器不存在")
}

// SaveClient 新增或更新一个导出的客户端设备。
func (s *Service) SaveClient(draft model.ClientDevice) (model.ClientDevice, error) {
	draft.Name = strings.TrimSpace(draft.Name)
	draft.TunnelIP = strings.TrimSpace(draft.TunnelIP)
	if draft.Name == "" {
		return draft, errors.New("请填写客户端名称")
	}
	if draft.PrivateKey == "" {
		priv, pub, err := wg.GenerateKeyPair()
		if err != nil {
			return draft, err
		}
		draft.PrivateKey, draft.PublicKey = priv, pub
	} else {
		pub, err := wg.PublicKeyOf(draft.PrivateKey)
		if err != nil {
			return draft, err
		}
		draft.PublicKey = pub
	}
	if draft.PresharedKey == "" {
		psk, err := wg.GeneratePresharedKey()
		if err != nil {
			return draft, err
		}
		draft.PresharedKey = psk
	}
	if draft.Keepalive <= 0 {
		draft.Keepalive = 25
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if draft.Local {
		for i := range s.net.Clients {
			if s.net.Clients[i].Local && s.net.Clients[i].ID != draft.ID {
				return draft, errors.New("已存在本机客户端设备")
			}
		}
	}
	if draft.ID == "" {
		draft.ID = model.NewUUID()
		s.net.Clients = append(s.net.Clients, draft)
	} else {
		found := false
		for i := range s.net.Clients {
			if s.net.Clients[i].ID == draft.ID {
				s.net.Clients[i] = draft
				found = true
				break
			}
		}
		if !found {
			s.net.Clients = append(s.net.Clients, draft)
		}
	}
	if err := wg.AutoAssign(s.net); err != nil {
		return draft, err
	}
	for i := range s.net.Clients {
		if s.net.Clients[i].ID == draft.ID {
			draft = s.net.Clients[i]
		}
	}
	if err := settings.SaveNetwork(s.net); err != nil {
		return draft, err
	}
	return draft, nil
}

// DeleteClient 删除一个客户端设备。
func (s *Service) DeleteClient(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.net.Clients {
		if s.net.Clients[i].ID == id {
			s.net.Clients = append(s.net.Clients[:i], s.net.Clients[i+1:]...)
			return settings.SaveNetwork(s.net)
		}
	}
	return errors.New("客户端不存在")
}

// AutoAssignIPs 为缺少隧道 IP 的条目重新分配，并落盘。
func (s *Service) AutoAssignIPs() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := wg.AutoAssign(s.net); err != nil {
		return err
	}
	return settings.SaveNetwork(s.net)
}

// PreviewConfig 返回某台服务器的 wg0.conf 文本（不连接服务器）。
func (s *Service) PreviewConfig(serverID string) (string, error) {
	nw := s.Network()
	for i := range nw.Servers {
		if nw.Servers[i].ID == serverID {
			return wg.BuildServerConfig(&nw, &nw.Servers[i])
		}
	}
	return "", errors.New("服务器不存在")
}

// ExportClientConfig 生成客户端设备的 WireGuard 配置文本。
func (s *Service) ExportClientConfig(clientID string) (string, error) {
	nw := s.Network()
	var client *model.ClientDevice
	for i := range nw.Clients {
		if nw.Clients[i].ID == clientID {
			client = &nw.Clients[i]
			break
		}
	}
	if client == nil {
		return "", errors.New("客户端不存在")
	}
	var hub *model.Server
	for i := range nw.Servers {
		if nw.Servers[i].Role == model.RoleHub {
			hub = &nw.Servers[i]
			break
		}
	}
	if hub == nil {
		return "", errors.New("组网中缺少 Hub")
	}
	return wg.BuildClientConfig(&nw, client, hub)
}

// ApplyAll 应用配置到全部服务器：Hub 先，Spoke 后（Spoke 最多并行 4 台）。
func (s *Service) ApplyAll(opts ApplyOptions) ([]ApplyResult, error) {
	nw := s.Network()
	if issues := wg.Validate(&nw); len(issues) > 0 {
		for _, is := range issues {
			if is.Level == "error" {
				return nil, fmt.Errorf("配置校验未通过：%s", is.Message)
			}
		}
	}

	// Hub 优先
	var hubIdx []int
	var spokeIdx []int
	for i := range nw.Servers {
		if nw.Servers[i].Role == model.RoleHub {
			hubIdx = append(hubIdx, i)
		} else {
			spokeIdx = append(spokeIdx, i)
		}
	}
	order := append(hubIdx, spokeIdx...)
	total := len(order)
	if total == 0 {
		return []ApplyResult{}, nil
	}

	results := make([]ApplyResult, total)

	var wgGroup sync.WaitGroup
	sem := make(chan struct{}, 4) // 并发上限
	var doneCount int
	var doneMu sync.Mutex

	runOne := func(pos int, srv model.Server) {
		defer wgGroup.Done()
		sem <- struct{}{}
		defer func() { <-sem }()

		res := ApplyResult{ServerID: srv.ID, Name: srv.Name}
		s.emitText("正在应用 " + srv.Name + "...")
		err := s.applyOne(&nw, &srv, opts.Passwords[srv.ID])
		if err != nil {
			res.Error = err.Error()
		} else {
			res.OK = true
		}
		results[pos] = res

		doneMu.Lock()
		doneCount++
		done := doneCount
		doneMu.Unlock()
		s.emitProgress(float64(done)*100/float64(total), fmt.Sprintf("已处理 %d/%d 台服务器", done, total))
	}

	// Hub 串行先执行（让监听端先就绪）
	hubPos := -1
	for pos, idx := range order {
		if nw.Servers[idx].Role == model.RoleHub {
			hubPos = pos
		}
	}
	for pos, idx := range order {
		if pos != hubPos {
			continue
		}
		wgGroup.Add(1)
		runOne(pos, nw.Servers[idx])
	}
	wgGroup.Wait()

	// Spoke 并行
	for pos, idx := range order {
		if pos == hubPos {
			continue
		}
		wgGroup.Add(1)
		go runOne(pos, nw.Servers[idx])
	}
	wgGroup.Wait()

	s.emitProgress(100, "全部服务器处理完成")
	return results, nil
}

// ApplyServer 应用配置到单台服务器。
func (s *Service) ApplyServer(serverID string, opts ApplyOptions) error {
	nw := s.Network()
	for i := range nw.Servers {
		if nw.Servers[i].ID == serverID {
			return s.applyOne(&nw, &nw.Servers[i], opts.Passwords[serverID])
		}
	}
	return errors.New("服务器不存在")
}

func (s *Service) applyOne(nw *model.Network, srv *model.Server, passwordOverride string) error {
	if !srv.Local && passwordOverride == "" && srv.SSHPassword == "" && srv.SSHKeyPath == "" {
		err := fmt.Errorf("未保存 SSH 密码且未设置私钥，无法连接 %s", srv.Name)
		s.emitStep(StepEvent{ServerID: srv.ID, Step: "ssh", State: "failed", Message: "缺少 SSH 凭据", Log: err.Error()})
		return err
	}
	err := provision.Deploy(nw, srv, passwordOverride, func(serverID, stepKey, state, message, log string) {
		s.emitStep(StepEvent{ServerID: serverID, Step: stepKey, State: state, Message: message, Log: log})
	})
	return err
}

// CheckStatus 逐台连接服务器采集 wg0 状态与握手情况（最多并行 4 台）。
func (s *Service) CheckStatus(opts ApplyOptions) []model.ServerStatus {
	nw := s.Network()
	total := len(nw.Servers)
	if total == 0 {
		return []model.ServerStatus{}
	}

	type collected struct {
		idx    int
		status provision.Status
	}
	collectedCh := make(chan collected, total)
	var group sync.WaitGroup
	sem := make(chan struct{}, 4)

	for i := range nw.Servers {
		group.Add(1)
		go func(idx int) {
			defer group.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			srv := nw.Servers[idx]
			st := provision.CollectStatus(&srv, opts.Passwords[srv.ID])
			collectedCh <- collected{idx: idx, status: st}
		}(i)
	}
	group.Wait()
	close(collectedCh)

	results := make([]provision.Status, total)
	for c := range collectedCh {
		results[c.idx] = c.status
	}

	now := time.Now()
	hubIdx := -1
	for i := range nw.Servers {
		if nw.Servers[i].Role == model.RoleHub {
			hubIdx = i
			break
		}
	}

	// 构造每台服务器对应的 pubkey → 最近握手（Hub 视角）
	hubHandshake := map[string]time.Time{}
	hubRX := map[string]uint64{}
	hubTX := map[string]uint64{}
	if hubIdx >= 0 && results[hubIdx].Dump != nil {
		for _, peer := range results[hubIdx].Dump.Peers {
			hubHandshake[peer.PublicKey] = peer.LatestHandshake
			hubRX[peer.PublicKey] = peer.RX
			hubTX[peer.PublicKey] = peer.TX
		}
	}

	statuses := make([]model.ServerStatus, 0, total)
	for i := range nw.Servers {
		srv := nw.Servers[i]
		st := results[i]
		out := model.ServerStatus{
			ServerID:     srv.ID,
			SSHAvailable: st.SSHAvailable,
			WGUp:         st.WGUp,
			PingOK:       st.PingOK,
			PingRTTMs:    st.PingRTTMs,
			LastError:    st.LastError,
			CheckedAt:    now.Format(time.RFC3339),
		}
		if srv.ProbeIP == "" {
			out.PingOK = false
			out.PingRTTMs = 0
		}
		if st.Dump != nil {
			out.PeerCount = len(st.Dump.Peers)
		}

		if srv.Role == model.RoleHub {
			out.Online = st.SSHAvailable && st.WGUp
			// Hub 自身显示所有 peer 中最新的握手，以及总和流量
			var latest time.Time
			for _, peer := range hubHandshake {
				if peer.After(latest) {
					latest = peer
				}
			}
			out.LatestHandshake = formatTime(latest)
			out.HandshakeAgeSec = ageSec(now, latest)
			for _, v := range hubRX {
				out.RX += v
			}
			for _, v := range hubTX {
				out.TX += v
			}
		} else {
			hs := hubHandshake[srv.PublicKey]
			if st.Dump != nil && len(st.Dump.Peers) > 0 {
				// Spoke 视角：对端是 Hub
				spokeHS := st.Dump.Peers[0].LatestHandshake
				if spokeHS.After(hs) {
					hs = spokeHS
				}
			}
			out.LatestHandshake = formatTime(hs)
			out.HandshakeAgeSec = ageSec(now, hs)
			out.RX = hubRX[srv.PublicKey]
			out.TX = hubTX[srv.PublicKey]
			out.Online = st.SSHAvailable && st.WGUp && !hs.IsZero() && ageSec(now, hs) <= 180
		}

		statuses = append(statuses, out)
	}

	s.mu.Lock()
	for _, st := range statuses {
		s.statuses[st.ServerID] = st
	}
	s.mu.Unlock()

	for _, st := range statuses {
		if s.OnStatus != nil {
			s.OnStatus(st)
		}
	}
	return statuses
}

// Ping 从指定服务器向目标地址发起 ping 探针。
func (s *Service) Ping(serverID, target, passwordOverride string) (model.PingResult, error) {
	nw := s.Network()
	var srv *model.Server
	for i := range nw.Servers {
		if nw.Servers[i].ID == serverID {
			srv = &nw.Servers[i]
			break
		}
	}
	if srv == nil {
		return model.PingResult{}, errors.New("服务器不存在")
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return model.PingResult{}, errors.New("请输入要 ping 的目标地址")
	}
	if srv.Local {
		raw, err := exec.Command("ping", "-n", "3", "-w", "2000", target).CombinedOutput()
		out := model.PingResult{Output: strings.TrimSpace(string(raw))}
		if err != nil {
			return out, fmt.Errorf("ping 失败: %w", err)
		}
		if rtt, ok := provision.ParseWindowsPing(string(raw)); ok {
			out.OK = true
			out.RTTMs = rtt
		}
		return out, nil
	}
	client, err := sshx.Dial(sshx.OptionsFromServer(*srv, passwordOverride))
	if err != nil {
		return model.PingResult{Output: err.Error()}, err
	}
	defer client.Close()
	res, err := client.Run(provision.PingCommandFor(srv, target, 3))
	if err != nil {
		return model.PingResult{Output: res.Output}, err
	}
	out := model.PingResult{Output: strings.TrimSpace(res.Output)}
	var rtt int
	var ok bool
	if srv.IsWindows() {
		rtt, ok = provision.ParseWindowsPing(res.Output)
	} else {
		rtt, ok = provision.ParsePing(res.Output)
	}
	if ok {
		out.OK = true
		out.RTTMs = rtt
	}
	return out, nil
}

// LocalClient 返回本机 Windows 客户端设备（未创建时返回 nil）。
func (s *Service) LocalClient() *model.ClientDevice {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.net.Clients {
		if s.net.Clients[i].Local {
			c := s.net.Clients[i].Clone()
			return &c
		}
	}
	return nil
}

// EnsureLocalClient 确保本机 Windows 客户端设备存在（不存在则自动创建并分配隧道 IP/密钥）。
func (s *Service) EnsureLocalClient() (model.ClientDevice, error) {
	if c := s.LocalClient(); c != nil {
		return *c, nil
	}
	name := "本机 Windows"
	if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
		name = "本机-" + host
	}
	return s.SaveClient(model.ClientDevice{Name: name, Local: true, Keepalive: 25})
}

// ConnectLocal 把本机 Windows 接入组网：生成本机客户端配置并启动 WireGuard 隧道服务。
// 注意：Hub 的配置需包含该客户端 peer，若尚未包含请先对 Hub 执行「应用」。
func (s *Service) ConnectLocal() (model.LocalStatus, error) {
	client, err := s.EnsureLocalClient()
	if err != nil {
		return model.LocalStatus{}, err
	}
	cfg, err := s.ExportClientConfig(client.ID)
	if err != nil {
		return model.LocalStatus{}, err
	}
	if err := winwg.Install(cfg); err != nil {
		st := winwg.Status()
		st.TunnelIP = client.TunnelIP
		return st, err
	}
	st := winwg.Status()
	st.TunnelIP = client.TunnelIP
	return st, nil
}

// DisconnectLocal 断开本机 Windows 的 WireGuard 隧道。
func (s *Service) DisconnectLocal() (model.LocalStatus, error) {
	err := winwg.Uninstall()
	st := s.LocalStatus()
	return st, err
}

// LocalStatus 返回本机 Windows 客户端隧道状态。
func (s *Service) LocalStatus() model.LocalStatus {
	st := winwg.Status()
	if c := s.LocalClient(); c != nil {
		st.TunnelIP = c.TunnelIP
	}
	return st
}

func normalizeLANs(lans []string) []string {
	out := make([]string, 0, len(lans))
	for _, lan := range lans {
		for _, part := range strings.FieldsFunc(lan, func(r rune) bool {
			return r == ',' || r == '，' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
		}) {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func ageSec(now, t time.Time) int {
	if t.IsZero() {
		return -1
	}
	d := now.Sub(t)
	if d < 0 {
		return 0
	}
	return int(d.Seconds())
}
