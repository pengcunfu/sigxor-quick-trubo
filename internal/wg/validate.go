package wg

import (
	"encoding/base64"
	"fmt"
	"net"
	"strings"

	"quicktrubo/internal/model"
)

// cidrPrefix 解析 CIDR 并返回掩码前缀长度。
func cidrPrefix(cidr string) (int, error) {
	_, ipnet, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil || ipnet.IP.To4() == nil {
		return 0, fmt.Errorf("无效的 IPv4 网段: %q", cidr)
	}
	ones, _ := ipnet.Mask.Size()
	return ones, nil
}

// Validate 校验整个组网配置，返回错误与警告列表。
func Validate(nw *model.Network) []model.ValidationIssue {
	var issues []model.ValidationIssue
	addErr := func(serverID, format string, args ...any) {
		issues = append(issues, model.ValidationIssue{Level: "error", ServerID: serverID, Message: fmt.Sprintf(format, args...)})
	}
	addWarn := func(serverID, format string, args ...any) {
		issues = append(issues, model.ValidationIssue{Level: "warning", ServerID: serverID, Message: fmt.Sprintf(format, args...)})
	}

	if strings.TrimSpace(nw.TunnelCIDR) == "" {
		addErr("", "隧道网段不能为空")
		return issues
	}
	_, tunnelNet, err := net.ParseCIDR(strings.TrimSpace(nw.TunnelCIDR))
	if err != nil || tunnelNet.IP.To4() == nil {
		addErr("", "隧道网段 %q 不是有效的 IPv4 网段", nw.TunnelCIDR)
		return issues
	}
	tunnelOnes, tunnelBits := tunnelNet.Mask.Size()
	if tunnelBits != 32 || tunnelOnes > 24 {
		addErr("", "隧道网段 %s 掩码过大（推荐 /24 或更小）", nw.TunnelCIDR)
	}

	hubCount := 0
	for i := range nw.Servers {
		if nw.Servers[i].Role == model.RoleHub {
			hubCount++
		}
	}
	if hubCount == 0 {
		addErr("", "组网中必须有一台角色为 Hub 的服务器")
	} else if hubCount > 1 {
		addErr("", "组网中只能有一台 Hub（当前 %d 台）", hubCount)
	}

	// 隧道地址
	type usedAddr struct {
		owner string
	}
	used := make(map[string]usedAddr)
	registerIP := func(serverID, ip, owner string) {
		ip = strings.TrimSpace(ip)
		if ip == "" {
			return
		}
		if err := validateHostIP(ip, tunnelNet); err != nil {
			addErr(serverID, "%s 的隧道 IP %s 无效：%v", owner, ip, err)
			return
		}
		if prev, ok := used[ip]; ok {
			addErr(serverID, "隧道 IP %s 重复（%s 与 %s）", ip, prev.owner, owner)
			return
		}
		used[ip] = usedAddr{owner: owner}
	}

	// 内网网段重叠检查
	type lanEntry struct {
		serverID string
		owner    string
		cidr     string
		ipnet    *net.IPNet
	}
	var lans []lanEntry
	addLAN := func(serverID, owner, raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		ip, ipnet, err := net.ParseCIDR(raw)
		if err != nil || ip.To4() == nil {
			addErr(serverID, "%s 的内网网段 %q 不是有效的 IPv4 网段（示例：10.20.0.0/16）", owner, raw)
			return
		}
		ones, bits := ipnet.Mask.Size()
		if ones == 0 && bits == 32 {
			addErr(serverID, "%s 的内网网段不能是 0.0.0.0/0", owner)
			return
		}
		if ipnet.Contains(tunnelNet.IP) || tunnelNet.Contains(ipnet.IP) {
			addErr(serverID, "%s 的内网网段 %s 与隧道网段 %s 重叠", owner, raw, nw.TunnelCIDR)
			return
		}
		for _, other := range lans {
			// 只报一次（后出现的报）
			if ipnet.Contains(other.ipnet.IP) || other.ipnet.Contains(ipnet.IP) {
				addErr(serverID, "%s 的内网网段 %s 与 %s 的内网网段 %s 重叠", owner, raw, other.owner, other.cidr)
			}
		}
		lans = append(lans, lanEntry{serverID: serverID, owner: owner, cidr: raw, ipnet: ipnet})
	}

	for i := range nw.Servers {
		s := &nw.Servers[i]
		owner := displayName(s)
		serverID := s.ID

		if !s.Role.Valid() {
			addErr(serverID, "%s 的角色 %q 无效（应为 hub 或 spoke）", owner, s.Role)
		}
		if strings.TrimSpace(s.Name) == "" {
			addWarn(serverID, "服务器缺少名称")
		}
		if s.Local {
			// 本机 Windows 节点：不需要 SSH 凭据；但本机作为 Hub 时仍需公网地址供对端连接
			if s.Role == model.RoleHub && strings.TrimSpace(s.SSHHost) == "" {
				addErr(serverID, "%s（本机 Hub）需要填写公网地址，供 Spoke 与客户端连接", owner)
			}
		} else if strings.TrimSpace(s.SSHHost) == "" {
			addErr(serverID, "%s 缺少 SSH 地址", owner)
		} else {
			if ip := net.ParseIP(strings.TrimSpace(s.SSHHost)); ip != nil && isPrivateIP(ip) && s.Role == model.RoleHub {
				addWarn(serverID, "%s（Hub）的公网地址 %s 看起来是内网地址，Spoke 可能无法连入", owner, s.SSHHost)
			}
			if s.SSHPort != 0 && (s.SSHPort < 1 || s.SSHPort > 65535) {
				addErr(serverID, "%s 的 SSH 端口 %d 无效", owner, s.SSHPort)
			}
			if strings.TrimSpace(s.SSHUser) == "" {
				addErr(serverID, "%s 缺少 SSH 用户名", owner)
			}
		}
		if s.IsWindows() && s.SNAT {
			addWarn(serverID, "%s 是 Windows 节点，暂不支持 SNAT；如需内网主机互访请在路由器添加静态路由", owner)
		}
		if s.Role == model.RoleHub && (s.WGPort < 1 || s.WGPort > 65535) {
			addErr(serverID, "%s 的 WireGuard 端口 %d 无效", owner, s.WGPort)
		}
		if s.MTU != 0 && (s.MTU < 576 || s.MTU > 1500) {
			addErr(serverID, "%s 的 MTU %d 超出合理范围（576–1500）", owner, s.MTU)
		}

		registerIP(serverID, s.TunnelIP, owner)
		if strings.TrimSpace(s.TunnelIP) == "" {
			addErr(serverID, "%s 缺少隧道 IP", owner)
		}
		if s.PrivateKey == "" || s.PublicKey == "" {
			addErr(serverID, "%s 缺少 WireGuard 密钥", owner)
		} else {
			if _, err := base64.StdEncoding.DecodeString(s.PrivateKey); err != nil {
				addErr(serverID, "%s 的私钥格式错误", owner)
			}
			if _, err := base64.StdEncoding.DecodeString(s.PublicKey); err != nil {
				addErr(serverID, "%s 的公钥格式错误", owner)
			}
		}
		if s.Role == model.RoleSpoke && s.PresharedKey == "" {
			addWarn(serverID, "%s 缺少预共享密钥（仍可工作，但建议生成）", owner)
		}
		if s.Role == model.RoleSpoke && strings.TrimSpace(s.SSHHost) == "" {
			// 已报
		}
		for _, lan := range s.LANs {
			addLAN(serverID, owner, lan)
		}
		if s.SNAT && strings.TrimSpace(s.LANInterface) == "" && len(s.LANs) > 0 {
			// 留空表示自动探测默认路由网卡，不视为问题
		}
	}

	localClientCount := 0
	for i := range nw.Clients {
		c := &nw.Clients[i]
		owner := displayNameClient(c)
		if c.Local {
			localClientCount++
			if localClientCount > 1 {
				addErr("", "只能有一个「本机」客户端设备")
			}
		}
		if strings.TrimSpace(c.Name) == "" {
			addWarn("", "客户端缺少名称")
		}
		registerIP("", c.TunnelIP, "客户端 "+owner)
		if strings.TrimSpace(c.TunnelIP) == "" {
			addErr("", "客户端 %s 缺少隧道 IP", owner)
		}
		if c.PrivateKey == "" || c.PublicKey == "" {
			addErr("", "客户端 %s 缺少 WireGuard 密钥", owner)
		}
	}

	return issues
}

// validateHostIP 检查 ip 是否为 ipnet 内可用的主机地址（非网络地址/广播地址）。
func validateHostIP(ip string, ipnet *net.IPNet) error {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil || parsed.To4() == nil {
		return fmt.Errorf("不是有效的 IPv4 地址")
	}
	if !ipnet.Contains(parsed) {
		return fmt.Errorf("不在隧道网段 %s 内", ipnet.String())
	}
	ones, bits := ipnet.Mask.Size()
	if bits == 32 && ones <= 30 {
		ip4 := parsed.To4()
		mask := ipnet.Mask
		network := make(net.IP, 4)
		broadcast := make(net.IP, 4)
		for j := 0; j < 4; j++ {
			network[j] = ip4[j] & mask[j]
			broadcast[j] = ip4[j] | ^mask[j]
		}
		if ip4.Equal(network) || ip4.Equal(broadcast) {
			return fmt.Errorf("不能使用网络地址或广播地址")
		}
	}
	return nil
}

func isPrivateIP(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback()
}

// AutoAssign 为缺少隧道 IP 的服务器与客户端按顺序分配可用地址。
// Hub 优先取网段第一个主机地址（如 10.99.0.1），其次 Spoke，最后客户端。
func AutoAssign(nw *model.Network) error {
	ipnet, first, last, err := hostRange(nw.TunnelCIDR)
	if err != nil {
		return err
	}

	used := make(map[string]bool)
	for i := range nw.Servers {
		if ip := strings.TrimSpace(nw.Servers[i].TunnelIP); ip != "" {
			used[ip] = true
		}
	}
	for i := range nw.Clients {
		if ip := strings.TrimSpace(nw.Clients[i].TunnelIP); ip != "" {
			used[ip] = true
		}
	}

	// 收集待分配顺序：Hub → Spoke → 客户端
	order := make([]*string, 0, len(nw.Servers)+len(nw.Clients))
	for i := range nw.Servers {
		if nw.Servers[i].Role == model.RoleHub && strings.TrimSpace(nw.Servers[i].TunnelIP) == "" {
			order = append(order, &nw.Servers[i].TunnelIP)
		}
	}
	for i := range nw.Servers {
		if nw.Servers[i].Role != model.RoleHub && strings.TrimSpace(nw.Servers[i].TunnelIP) == "" {
			order = append(order, &nw.Servers[i].TunnelIP)
		}
	}
	for i := range nw.Clients {
		if strings.TrimSpace(nw.Clients[i].TunnelIP) == "" {
			order = append(order, &nw.Clients[i].TunnelIP)
		}
	}
	if len(order) == 0 {
		return nil
	}

	candidate := make(net.IP, 4)
	copy(candidate, first.To4())
	for _, target := range order {
		found := false
		for tries := 0; tries < 1<<16; tries++ {
			if candidate.To4() == nil || !ipnet.Contains(candidate) || ipLess(last, candidate) {
				break
			}
			ipStr := candidate.String()
			if !used[ipStr] {
				*target = ipStr
				used[ipStr] = true
				found = true
				break
			}
			incrementIP(candidate)
		}
		if !found {
			return fmt.Errorf("隧道网段 %s 已无可用地址", nw.TunnelCIDR)
		}
		incrementIP(candidate)
	}
	return nil
}

// hostRange 返回网段的第一个/最后一个可用主机地址。
func hostRange(cidr string) (ipnet *net.IPNet, first, last net.IP, err error) {
	_, ipnet, err = net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil || ipnet.IP.To4() == nil {
		return nil, nil, nil, fmt.Errorf("无效的隧道网段: %q", cidr)
	}
	ones, bits := ipnet.Mask.Size()
	if bits != 32 || ones > 30 {
		return nil, nil, nil, fmt.Errorf("隧道网段 %s 掩码过大（最大 /30）", cidr)
	}
	base := ipnet.IP.To4()
	network := make(net.IP, 4)
	broadcast := make(net.IP, 4)
	for j := 0; j < 4; j++ {
		network[j] = base[j] & ipnet.Mask[j]
		broadcast[j] = base[j] | ^ipnet.Mask[j]
	}
	return ipnet, nextIP(network), prevIP(broadcast), nil
}

func nextIP(ip net.IP) net.IP {
	out := make(net.IP, 4)
	copy(out, ip.To4())
	incrementIP(out)
	return out
}

func prevIP(ip net.IP) net.IP {
	out := make(net.IP, 4)
	copy(out, ip.To4())
	for j := 3; j >= 0; j-- {
		out[j]--
		if out[j] != 0xFF {
			break
		}
	}
	return out
}

func incrementIP(ip net.IP) {
	for j := 3; j >= 0; j-- {
		ip[j]++
		if ip[j] != 0 {
			break
		}
	}
}

// ipLess 报告 a 是否小于 b（仅 IPv4）。
func ipLess(a, b net.IP) bool {
	a4, b4 := a.To4(), b.To4()
	if a4 == nil || b4 == nil {
		return false
	}
	for j := 0; j < 4; j++ {
		if a4[j] != b4[j] {
			return a4[j] < b4[j]
		}
	}
	return false
}
