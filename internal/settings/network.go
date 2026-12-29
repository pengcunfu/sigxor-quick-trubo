package settings

import (
	"encoding/json"
	"os"
	"path/filepath"

	"quicktrubo/internal/model"
)

// Dir 返回应用数据目录：%LOCALAPPDATA%\quicktrubo。
func Dir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.Getenv("APPDATA")
	}
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, "AppData", "Local")
	}
	return filepath.Join(base, "quicktrubo")
}

// NetworkPath 返回 network.json 的完整路径。
func NetworkPath() string { return filepath.Join(Dir(), "network.json") }

// LoadNetwork 读取组网配置；文件不存在或损坏时返回默认配置。
func LoadNetwork() *model.Network {
	data, err := os.ReadFile(NetworkPath())
	if err != nil {
		return model.DefaultNetwork()
	}
	var net model.Network
	if err := json.Unmarshal(data, &net); err != nil {
		return model.DefaultNetwork()
	}
	if net.TunnelCIDR == "" {
		net.TunnelCIDR = "10.99.0.0/24"
	}
	if net.Name == "" {
		net.Name = "默认组网"
	}
	if net.Servers == nil {
		net.Servers = []model.Server{}
	}
	if net.Clients == nil {
		net.Clients = []model.ClientDevice{}
	}
	return &net
}

// SaveNetwork 将组网配置写入 network.json（自动创建目录，带缩进）。
func SaveNetwork(net *model.Network) error {
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(net, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(NetworkPath(), data, 0o600)
}

// KnownHosts 保存 SSH 主机指纹（首次连接信任 TOFU）。
type KnownHosts struct {
	Entries map[string]string `json:"entries"` // "host:port" -> known_hosts 指纹行
}

// KnownHostsPath 返回 known_hosts.json 的完整路径。
func KnownHostsPath() string { return filepath.Join(Dir(), "known_hosts.json") }

// LoadKnownHosts 读取已知主机指纹。
func LoadKnownHosts() *KnownHosts {
	kh := &KnownHosts{Entries: map[string]string{}}
	data, err := os.ReadFile(KnownHostsPath())
	if err != nil {
		return kh
	}
	if err := json.Unmarshal(data, kh); err != nil || kh.Entries == nil {
		kh.Entries = map[string]string{}
	}
	return kh
}

// SaveKnownHosts 保存已知主机指纹。
func SaveKnownHosts(kh *KnownHosts) error {
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	if kh.Entries == nil {
		kh.Entries = map[string]string{}
	}
	data, err := json.MarshalIndent(kh, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(KnownHostsPath(), data, 0o600)
}
