package wg

import (
	"fmt"
	"strings"

	"quicktrubo/internal/model"
)

// InterfaceName 是隧道网卡名称。
const InterfaceName = "wg0"

// DefaultMTU 是隧道默认 MTU。
const DefaultMTU = 1420

// DefaultWGPort 是 WireGuard 默认监听端口。
const DefaultWGPort = 51820

// BuildServerConfig 按服务器角色生成 wg0.conf。
func BuildServerConfig(net *model.Network, srv *model.Server) (string, error) {
	switch srv.Role {
	case model.RoleHub:
		return BuildHubConfig(net, srv)
	case model.RoleSpoke:
		return BuildSpokeConfig(net, srv)
	default:
		return "", fmt.Errorf("未知角色: %q", srv.Role)
	}
}

// BuildHubConfig 生成 Hub 的 wg0.conf。
func BuildHubConfig(net *model.Network, hub *model.Server) (string, error) {
	if hub == nil {
		return "", fmt.Errorf("缺少 Hub")
	}
	prefix, err := cidrPrefix(net.TunnelCIDR)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("# managed by quicktrubo\n")
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "Address = %s/%d\n", hub.TunnelIP, prefix)
	fmt.Fprintf(&b, "ListenPort = %d\n", portOrDefault(hub.WGPort))
	fmt.Fprintf(&b, "PrivateKey = %s\n", hub.PrivateKey)
	fmt.Fprintf(&b, "MTU = %d\n", mtuOrDefault(hub.MTU))

	if !hub.IsWindows() {
		writeForwardRules(&b, hub, net)
	}

	for i := range net.Servers {
		spoke := &net.Servers[i]
		if spoke.ID == hub.ID || spoke.Role != model.RoleSpoke {
			continue
		}
		if spoke.PrivateKey == "" || spoke.PublicKey == "" {
			return "", fmt.Errorf("Spoke %s 缺少密钥", displayName(spoke))
		}
		if spoke.TunnelIP == "" {
			return "", fmt.Errorf("Spoke %s 缺少隧道 IP", displayName(spoke))
		}
		fmt.Fprintf(&b, "\n[Peer]\n# %s\n", displayName(spoke))
		fmt.Fprintf(&b, "PublicKey = %s\n", spoke.PublicKey)
		if spoke.PresharedKey != "" {
			fmt.Fprintf(&b, "PresharedKey = %s\n", spoke.PresharedKey)
		}
		allowed := []string{spoke.TunnelIP + "/32"}
		for _, lan := range cleanLANs(spoke.LANs) {
			allowed = append(allowed, lan)
		}
		fmt.Fprintf(&b, "AllowedIPs = %s\n", strings.Join(allowed, ", "))
	}

	for i := range net.Clients {
		c := &net.Clients[i]
		if c.PublicKey == "" || c.TunnelIP == "" {
			return "", fmt.Errorf("客户端 %s 缺少密钥或隧道 IP", displayNameClient(c))
		}
		fmt.Fprintf(&b, "\n[Peer]\n# 客户端 %s\n", displayNameClient(c))
		fmt.Fprintf(&b, "PublicKey = %s\n", c.PublicKey)
		if c.PresharedKey != "" {
			fmt.Fprintf(&b, "PresharedKey = %s\n", c.PresharedKey)
		}
		fmt.Fprintf(&b, "AllowedIPs = %s/32\n", c.TunnelIP)
	}
	return b.String(), nil
}

// BuildSpokeConfig 生成 Spoke 的 wg0.conf（指向 Hub）。
func BuildSpokeConfig(net *model.Network, spoke *model.Server) (string, error) {
	if spoke == nil {
		return "", fmt.Errorf("缺少 Spoke")
	}
	hub := findHub(net)
	if hub == nil {
		return "", fmt.Errorf("组网中缺少 Hub，无法生成 Spoke 配置")
	}
	if hub.PublicKey == "" || hub.TunnelIP == "" {
		return "", fmt.Errorf("Hub 缺少密钥或隧道 IP")
	}
	if spoke.PrivateKey == "" || spoke.PublicKey == "" {
		return "", fmt.Errorf("Spoke %s 缺少密钥", displayName(spoke))
	}
	prefix, err := cidrPrefix(net.TunnelCIDR)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("# managed by quicktrubo\n")
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "Address = %s/%d\n", spoke.TunnelIP, prefix)
	fmt.Fprintf(&b, "PrivateKey = %s\n", spoke.PrivateKey)
	fmt.Fprintf(&b, "MTU = %d\n", mtuOrDefault(spoke.MTU))

	if !spoke.IsWindows() {
		writeForwardRules(&b, spoke, net)
	}

	b.WriteString("\n[Peer]\n# Hub\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", hub.PublicKey)
	if spoke.PresharedKey != "" {
		fmt.Fprintf(&b, "PresharedKey = %s\n", spoke.PresharedKey)
	}
	fmt.Fprintf(&b, "Endpoint = %s:%d\n", hub.SSHHost, portOrDefault(hub.WGPort))
	fmt.Fprintf(&b, "AllowedIPs = %s\n", strings.Join(spokeAllowedIPs(net, spoke, hub), ", "))
	b.WriteString("PersistentKeepalive = 25\n")
	return b.String(), nil
}

// BuildClientConfig 生成普通 WireGuard 客户端（笔记本接入全部内网）的配置。
func BuildClientConfig(net *model.Network, client *model.ClientDevice, hub *model.Server) (string, error) {
	if client == nil || hub == nil {
		return "", fmt.Errorf("缺少客户端或 Hub")
	}
	if hub.PublicKey == "" {
		return "", fmt.Errorf("Hub 缺少公钥")
	}
	prefix, err := cidrPrefix(net.TunnelCIDR)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("# managed by quicktrubo\n")
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "Address = %s/%d\n", client.TunnelIP, prefix)
	fmt.Fprintf(&b, "PrivateKey = %s\n", client.PrivateKey)
	fmt.Fprintf(&b, "MTU = %d\n", DefaultMTU)

	b.WriteString("\n[Peer]\n# Hub\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", hub.PublicKey)
	if client.PresharedKey != "" {
		fmt.Fprintf(&b, "PresharedKey = %s\n", client.PresharedKey)
	}
	fmt.Fprintf(&b, "Endpoint = %s:%d\n", hub.SSHHost, portOrDefault(hub.WGPort))
	fmt.Fprintf(&b, "AllowedIPs = %s\n", strings.Join(clientAllowedIPs(net), ", "))
	keepalive := client.Keepalive
	if keepalive <= 0 {
		keepalive = 25
	}
	fmt.Fprintf(&b, "PersistentKeepalive = %d\n", keepalive)
	return b.String(), nil
}

// writeForwardRules 写入开启转发与 FORWARD 放行规则，以及按需的 SNAT 规则。
func writeForwardRules(b *strings.Builder, srv *model.Server, net *model.Network) {
	b.WriteString("PostUp = sysctl -w net.ipv4.ip_forward=1\n")
	b.WriteString("PostUp = iptables -I FORWARD -i " + InterfaceName + " -j ACCEPT\n")
	b.WriteString("PostUp = iptables -I FORWARD -o " + InterfaceName + " -j ACCEPT\n")

	if srv.SNAT {
		outIf := srv.LANInterface
		if outIf == "" {
			outIf = "$(ip -4 route show default | awk '{print $5; exit}')"
		}
		for _, src := range sNatSources(net, srv) {
			fmt.Fprintf(b, "PostUp = iptables -t nat -A POSTROUTING -s %s -o %s -j MASQUERADE\n", src, outIf)
			fmt.Fprintf(b, "PostDown = iptables -t nat -D POSTROUTING -s %s -o %s -j MASQUERADE\n", src, outIf)
		}
	}

	b.WriteString("PostDown = iptables -D FORWARD -o " + InterfaceName + " -j ACCEPT\n")
	b.WriteString("PostDown = iptables -D FORWARD -i " + InterfaceName + " -j ACCEPT\n")
}

// sNatSources 返回进入本站内网时会被伪装的源网段：隧道网段 + 其他站点的内网网段。
func sNatSources(net *model.Network, self *model.Server) []string {
	out := []string{net.TunnelCIDR}
	for i := range net.Servers {
		s := &net.Servers[i]
		if s.ID == self.ID {
			continue
		}
		out = append(out, cleanLANs(s.LANs)...)
	}
	return out
}

// spokeAllowedIPs 返回 Spoke 指向 Hub 的 AllowedIPs：
// 隧道网段 + Hub 内网 + 其他 Spoke 内网（不含本站内网）。
func spokeAllowedIPs(net *model.Network, self, hub *model.Server) []string {
	out := []string{net.TunnelCIDR}
	out = append(out, cleanLANs(hub.LANs)...)
	for i := range net.Servers {
		s := &net.Servers[i]
		if s.ID == self.ID || s.ID == hub.ID || s.Role != model.RoleSpoke {
			continue
		}
		out = append(out, cleanLANs(s.LANs)...)
	}
	return dedupeStrings(out)
}

// clientAllowedIPs 返回客户端配置的 AllowedIPs：隧道网段 + 所有服务器内网。
func clientAllowedIPs(net *model.Network) []string {
	out := []string{net.TunnelCIDR}
	for i := range net.Servers {
		out = append(out, cleanLANs(net.Servers[i].LANs)...)
	}
	return dedupeStrings(out)
}

func findHub(net *model.Network) *model.Server {
	for i := range net.Servers {
		if net.Servers[i].Role == model.RoleHub {
			return &net.Servers[i]
		}
	}
	return nil
}

func cleanLANs(lans []string) []string {
	out := make([]string, 0, len(lans))
	for _, lan := range lans {
		lan = strings.TrimSpace(lan)
		if lan != "" {
			out = append(out, lan)
		}
	}
	return out
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func displayName(s *model.Server) string {
	if s.Name != "" {
		return s.Name
	}
	return s.SSHHost
}

func displayNameClient(c *model.ClientDevice) string {
	if c.Name != "" {
		return c.Name
	}
	return c.TunnelIP
}

func portOrDefault(p int) int {
	if p > 0 && p <= 65535 {
		return p
	}
	return DefaultWGPort
}

func mtuOrDefault(m int) int {
	if m > 0 {
		return m
	}
	return DefaultMTU
}
