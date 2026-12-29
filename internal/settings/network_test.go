package settings

import (
	"testing"

	"quicktrubo/internal/model"
)

func TestNetworkStoreRoundTrip(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())

	// 文件不存在 → 默认配置
	n := LoadNetwork()
	if n.TunnelCIDR != "10.99.0.0/24" || len(n.Servers) != 0 {
		t.Fatalf("unexpected default network: %+v", n)
	}

	n.Servers = append(n.Servers, model.Server{
		ID: "h1", Name: "ali-hk", Role: model.RoleHub, SSHHost: "203.0.113.1",
		TunnelIP: "10.99.0.1", LANs: []string{"10.10.0.0/16"},
	})
	if err := SaveNetwork(n); err != nil {
		t.Fatalf("SaveNetwork: %v", err)
	}
	loaded := LoadNetwork()
	if len(loaded.Servers) != 1 || loaded.Servers[0].Name != "ali-hk" || loaded.Servers[0].LANs[0] != "10.10.0.0/16" {
		t.Fatalf("round trip mismatch: %+v", loaded)
	}
}

func TestNetworkStoreInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	if err := writeFile(NetworkPath(), "{broken"); err != nil {
		t.Fatal(err)
	}
	n := LoadNetwork()
	if n.TunnelCIDR != "10.99.0.0/24" {
		t.Fatalf("invalid json should fall back to defaults, got %+v", n)
	}
}

func TestKnownHostsRoundTrip(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	kh := LoadKnownHosts()
	kh.Entries["203.0.113.1:22"] = "203.0.113.1 ssh-ed25519 AAAA..."
	if err := SaveKnownHosts(kh); err != nil {
		t.Fatalf("SaveKnownHosts: %v", err)
	}
	got := LoadKnownHosts()
	if got.Entries["203.0.113.1:22"] == "" {
		t.Fatalf("known host lost: %+v", got)
	}
}
