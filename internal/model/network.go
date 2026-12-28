package model

import "strings"

// ServerRole 服务器在组网中的角色。
type ServerRole string

const (
	RoleHub   ServerRole = "hub"
	RoleSpoke ServerRole = "spoke"
)

// 节点操作系统标识。
const (
	OSLinux   = "linux"
	OSWindows = "windows"
)

// Valid 报告角色是否有效。
func (r ServerRole) Valid() bool { return r == RoleHub || r == RoleSpoke }

// String 返回角色名称（用于界面显示）。
func (r ServerRole) String() string {
	switch r {
	case RoleHub:
		return "Hub"
	case RoleSpoke:
		return "Spoke"
	default:
		return string(r)
	}
}

// Server 是一台参与内网互联的服务器。
type Server struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Role  ServerRole `json:"role"`
	OS    string     `json:"os,omitempty"`    // linux（默认）| windows
	Local bool       `json:"local,omitempty"` // true = 运行控制台的这台 Windows 电脑本身，无需 SSH

	// SSH 接入
	SSHHost      string `json:"sshHost"`
	SSHPort      int    `json:"sshPort"`
	SSHUser      string `json:"sshUser"`
	SSHPassword  string `json:"sshPassword,omitempty"`
	SSHKeyPath   string `json:"sshKeyPath,omitempty"`
	SudoPassword string `json:"sudoPassword,omitempty"`

	// WireGuard
	WGPort       int    `json:"wgPort"`
	TunnelIP     string `json:"tunnelIp"`
	PrivateKey   string `json:"privateKey,omitempty"`
	PublicKey    string `json:"publicKey,omitempty"`
	PresharedKey string `json:"presharedKey,omitempty"`
	MTU          int    `json:"mtu"`

	// 内网
	LANs         []string `json:"lans"`
	LANInterface string   `json:"lanInterface,omitempty"`
	SNAT         bool     `json:"snat"`
	ProbeIP      string   `json:"probeIp,omitempty"`
}

// IsWindows 报告该节点是否运行在 Windows 上（本机节点固定为 Windows）。
func (s Server) IsWindows() bool {
	return s.Local || strings.EqualFold(s.OS, OSWindows)
}

// Clone 返回服务器的深拷贝。
func (s Server) Clone() Server {
	c := s
	c.LANs = append([]string{}, s.LANs...)
	return c
}

// ClientDevice 是导出的普通 WireGuard 客户端（笔记本/办公机接入全部内网）。
type ClientDevice struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	TunnelIP     string `json:"tunnelIp"`
	PrivateKey   string `json:"privateKey,omitempty"`
	PublicKey    string `json:"publicKey,omitempty"`
	PresharedKey string `json:"presharedKey,omitempty"`
	Keepalive    int    `json:"keepalive"`
	Local        bool   `json:"local,omitempty"` // 本机 Windows 一键接入使用的客户端
}

// Clone 返回客户端设备的深拷贝。
func (c ClientDevice) Clone() ClientDevice { return c }

// Network 是一个组网（一套 Hub-and-Spoke 配置）。
type Network struct {
	Name       string         `json:"name"`
	TunnelCIDR string         `json:"tunnelCidr"`
	Servers    []Server       `json:"servers"`
	Clients    []ClientDevice `json:"clients"`
}

// Clone 返回组网的深拷贝。
func (n Network) Clone() Network {
	out := n
	out.Servers = make([]Server, len(n.Servers))
	for i := range n.Servers {
		out.Servers[i] = n.Servers[i].Clone()
	}
	out.Clients = make([]ClientDevice, len(n.Clients))
	for i := range n.Clients {
		out.Clients[i] = n.Clients[i].Clone()
	}
	return out
}

// DefaultNetwork 返回默认组网配置。
func DefaultNetwork() *Network {
	return &Network{
		Name:       "默认组网",
		TunnelCIDR: "10.99.0.0/24",
		Servers:    []Server{},
		Clients:    []ClientDevice{},
	}
}

// DefaultServer 返回指定角色的默认服务器草稿。
func DefaultServer(role ServerRole) Server {
	return Server{
		Role:    role,
		OS:      OSLinux,
		SSHPort: 22,
		WGPort:  51820,
		MTU:     1420,
		LANs:    []string{},
	}
}

// ServerStatus 是单台服务器的运行态（不落盘）。
type ServerStatus struct {
	ServerID        string `json:"serverId"`
	SSHAvailable    bool   `json:"sshAvailable"`
	WGUp            bool   `json:"wgUp"`
	Online          bool   `json:"online"`
	LatestHandshake string `json:"latestHandshake"`
	HandshakeAgeSec int    `json:"handshakeAgeSec"`
	RX              uint64 `json:"rx"`
	TX              uint64 `json:"tx"`
	PeerCount       int    `json:"peerCount"`
	PingOK          bool   `json:"pingOk"`
	PingRTTMs       int    `json:"pingRttMs"`
	LastError       string `json:"lastError"`
	CheckedAt       string `json:"checkedAt"`
}

// ValidationIssue 是一条校验结果。
type ValidationIssue struct {
	Level    string `json:"level"` // error | warning
	ServerID string `json:"serverId,omitempty"`
	Message  string `json:"message"`
}

// PingResult 是一次 ping 探针的结果。
type PingResult struct {
	OK     bool   `json:"ok"`
	RTTMs  int    `json:"rttMs"`
	Output string `json:"output"`
}

// LocalStatus 是本机 Windows 客户端隧道的运行状态。
type LocalStatus struct {
	Installed       bool   `json:"installed"`       // 是否检测到 WireGuard for Windows
	Connected       bool   `json:"connected"`       // 隧道服务是否在运行
	InterfaceUp     bool   `json:"interfaceUp"`     // 隧道网卡是否就绪
	Handshake       string `json:"handshake"`       // 最近握手时间（RFC3339）
	HandshakeAgeSec int    `json:"handshakeAgeSec"` // 握手距今秒数
	RX              uint64 `json:"rx"`
	TX              uint64 `json:"tx"`
	TunnelIP        string `json:"tunnelIp"`
	ConfigPath      string `json:"configPath"`
	LastError       string `json:"lastError"`
}
