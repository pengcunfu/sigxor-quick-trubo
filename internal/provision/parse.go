package provision

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// HostInfo 是从目标机探测到的环境信息。
type HostInfo struct {
	OS           string // uname -s
	PkgManager   string // apt | dnf | yum | apk | ""
	HasWG        bool
	HasWgQuick   bool
	HasSystemd   bool
	DefaultIface string // 默认路由网卡
	UfwActive    bool
	FirewallD    bool
	HasIptables  bool
	Managed      bool // 现有 wg0.conf 是否由本程序生成
	HasWGConf    bool // 现有 wg0.conf 是否存在
}

// DetectScript 是探测目标机环境的只读命令，输出 `KEY=VALUE` 行。
const DetectScript = `set +e
echo "OS=$(uname -s 2>/dev/null)"
if command -v apt-get >/dev/null 2>&1; then echo "PKG=apt"
elif command -v dnf >/dev/null 2>&1; then echo "PKG=dnf"
elif command -v yum >/dev/null 2>&1; then echo "PKG=yum"
elif command -v apk >/dev/null 2>&1; then echo "PKG=apk"
else echo "PKG="; fi
command -v wg >/dev/null 2>&1 && echo "HAS_WG=1" || echo "HAS_WG=0"
command -v wg-quick >/dev/null 2>&1 && echo "HAS_WGQUICK=1" || echo "HAS_WGQUICK=0"
command -v systemctl >/dev/null 2>&1 && echo "HAS_SYSTEMD=1" || echo "HAS_SYSTEMD=0"
echo "DEFAULT_IFACE=$(ip -4 route show default 2>/dev/null | awk '{print $5; exit}')"
echo "UFW=$(command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | head -1 | grep -qi active && echo 1 || echo 0)"
echo "FIREWALLD=$(command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state 2>/dev/null | grep -q running && echo 1 || echo 0)"
echo "IPTABLES=$(command -v iptables >/dev/null 2>&1 && echo 1 || echo 0)"
if [ -f /etc/wireguard/wg0.conf ]; then
  echo "HAS_WGCONF=1"
  grep -qE "managed by (SigxorVpn|SigxorQuickTrubo|quicktrubo)" /etc/wireguard/wg0.conf 2>/dev/null && echo "MANAGED=1" || echo "MANAGED=0"
else
  echo "HAS_WGCONF=0"
  echo "MANAGED=0"
fi
`

// ParseDetect 解析探测脚本输出。
func ParseDetect(output string) HostInfo {
	var info HostInfo
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "OS":
			info.OS = val
		case "PKG":
			info.PkgManager = val
		case "HAS_WG":
			info.HasWG = val == "1"
		case "HAS_WGQUICK":
			info.HasWgQuick = val == "1"
		case "HAS_SYSTEMD":
			info.HasSystemd = val == "1"
		case "DEFAULT_IFACE":
			info.DefaultIface = val
		case "UFW":
			info.UfwActive = val == "1"
		case "FIREWALLD":
			info.FirewallD = val == "1"
		case "IPTABLES":
			info.HasIptables = val == "1"
		case "HAS_WGCONF":
			info.HasWGConf = val == "1"
		case "MANAGED":
			info.Managed = val == "1"
		}
	}
	return info
}

// InstallCommand 按包管理器返回安装 WireGuard 的命令；无法识别时返回提示。
func InstallCommand(pkgManager string) (string, error) {
	switch pkgManager {
	case "apt":
		return "DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq wireguard", nil
	case "dnf":
		return "dnf install -y -q wireguard-tools", nil
	case "yum":
		return "yum install -y -q epel-release && yum install -y -q wireguard-tools", nil
	case "apk":
		return "apk add --no-cache wireguard-tools", nil
	default:
		return "", fmt.Errorf("无法识别的包管理器 %q，请手动安装 wireguard，或检查是否为受支持的 Linux 发行版", pkgManager)
	}
}

// SysctlConf 是写入 /etc/sysctl.d/99-SigxorVpn.conf 的内容。
const SysctlConf = "# managed by SigxorVpn\nnet.ipv4.ip_forward = 1\n"

// UpCommand 返回启动隧道的命令。
func UpCommand(hasSystemd bool) string {
	if hasSystemd {
		return "systemctl enable wg-quick@wg0 >/dev/null 2>&1; systemctl restart wg-quick@wg0"
	}
	return "wg-quick down wg0 >/dev/null 2>&1; wg-quick up wg0"
}

// VerifyCommand 返回启动后的验证命令：接口存在、地址包含隧道 IP、路由经 wg0。
func VerifyCommand(tunnelIP string) string {
	return fmt.Sprintf(`set -e
wg show wg0 >/dev/null
ip -4 -o addr show wg0 | grep -q " %s/"`, tunnelIP)
}

// PingCommand 返回一次 ping 探针命令（带超时）
func PingCommand(target string, count int) string {
	if count <= 0 {
		count = 1
	}
	return fmt.Sprintf("ping -c %d -W 2 -q %s", count, target)
}

// PingRTTRegex 从 ping 输出中提取平均延迟（ms）。
var PingRTTRegex = regexp.MustCompile(`rtt min/avg/max/[^=]+= [\d.]+/([\d.]+)/`)

// ParsePing 解析 ping 输出，返回 RTT 毫秒数（整数）。
func ParsePing(output string) (int, bool) {
	if m := PingRTTRegex.FindStringSubmatch(output); len(m) == 2 {
		var f float64
		if _, err := fmt.Sscanf(m[1], "%f", &f); err == nil {
			return int(f + 0.5), true
		}
	}
	return 0, false
}

// WGPeer 是 `wg show wg0 dump` 中的一条 peer 记录。
type WGPeer struct {
	PublicKey       string
	PresharedKey    string
	Endpoint        string
	AllowedIPs      string
	LatestHandshake time.Time
	RX              uint64
	TX              uint64
	PersistentKeep  int
}

// WGInterface 是 `wg show wg0 dump` 的解析结果。
type WGInterface struct {
	PrivateKey string
	PublicKey  string
	ListenPort int
	Peers      []WGPeer
}

// ParseWGDump 解析 `wg show wg0 dump` 的输出。
func ParseWGDump(output string) (*WGInterface, error) {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return nil, fmt.Errorf("wg show 输出为空")
	}
	first := strings.Split(strings.TrimSpace(lines[0]), "\t")
	if len(first) < 4 {
		return nil, fmt.Errorf("无法解析 wg dump 首行: %q", lines[0])
	}
	iface := &WGInterface{PrivateKey: first[0], PublicKey: first[1]}
	if _, err := fmt.Sscanf(first[2], "%d", &iface.ListenPort); err != nil {
		iface.ListenPort = 0
	}
	for _, line := range lines[1:] {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) < 8 {
			continue
		}
		peer := WGPeer{
			PublicKey:    fields[0],
			PresharedKey: fields[1],
			Endpoint:     fields[2],
			AllowedIPs:   fields[3],
		}
		if hs, err := parseUnix(fields[4]); err == nil && hs > 0 {
			peer.LatestHandshake = time.Unix(hs, 0)
		}
		fmt.Sscanf(fields[5], "%d", &peer.RX)
		fmt.Sscanf(fields[6], "%d", &peer.TX)
		fmt.Sscanf(fields[7], "%d", &peer.PersistentKeep)
		iface.Peers = append(iface.Peers, peer)
	}
	return iface, nil
}

func parseUnix(s string) (int64, error) {
	var v int64
	_, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &v)
	return v, err
}

// PeerOnline 报告 peer 的最近握手是否在 given 秒内。
func (p *WGPeer) Online(now time.Time, withinSec int) bool {
	if p.LatestHandshake.IsZero() {
		return false
	}
	return now.Sub(p.LatestHandshake) <= time.Duration(withinSec)*time.Second
}
