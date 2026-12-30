package main

import (
	"strings"
	"testing"

	"SigxorVpn/internal/interconnect"
	"SigxorVpn/internal/model"
)

func TestAppEndToEnd(t *testing.T) {
	t.Setenv("SIGXORVPN_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	app := NewApp()

	// 初始状态：空组网
	st := app.GetState()
	if st.Network.TunnelCIDR != "10.99.0.0/24" {
		t.Fatalf("unexpected default cidr: %+v", st.Network)
	}

	// 添加 Hub 与 Spoke，自动获得密钥与隧道 IP
	st, err := app.SaveServer(model.Server{
		Name: "ali-hk", Role: model.RoleHub, SSHHost: "203.0.113.1", SSHUser: "root", SSHPassword: "pw",
		LANs: []string{"10.10.0.0/16"},
	})
	if err != nil {
		t.Fatalf("SaveServer hub: %v", err)
	}
	hub := st.Network.Servers[0]
	if hub.TunnelIP != "10.99.0.1" || hub.PrivateKey == "" {
		t.Fatalf("hub auto fields missing: %+v", hub)
	}
	st, err = app.SaveServer(model.Server{
		Name: "sh-br", Role: model.RoleSpoke, SSHHost: "198.51.100.7", SSHUser: "root", SSHPassword: "pw",
		LANs: []string{"10.20.0.0/16"},
	})
	if err != nil {
		t.Fatalf("SaveServer spoke: %v", err)
	}
	if len(st.Issues) != 0 {
		t.Fatalf("expected valid network, got %+v", st.Issues)
	}

	// 配置预览
	hubCfg, err := app.PreviewConfig(hub.ID)
	if err != nil {
		t.Fatalf("PreviewConfig: %v", err)
	}
	if !strings.Contains(hubCfg, "ListenPort = 51820") || !strings.Contains(hubCfg, "AllowedIPs = 10.99.0.2/32, 10.20.0.0/16") {
		t.Fatalf("hub config unexpected:\n%s", hubCfg)
	}

	// 删除与校验
	spokeID := st.Network.Servers[1].ID
	st, err = app.DeleteServer(spokeID)
	if err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}
	if len(st.Network.Servers) != 1 {
		t.Fatalf("expected 1 server, got %d", len(st.Network.Servers))
	}

	// 无凭据的应用应报错而不是 panic
	st, _ = app.SaveServer(model.Server{Name: "nocred", Role: model.RoleSpoke, SSHHost: "198.51.100.9", SSHUser: "root"})
	var noCredID string
	for _, s := range st.Network.Servers {
		if s.Name == "nocred" {
			noCredID = s.ID
		}
	}
	if err := app.ApplyServer(noCredID, interconnect.ApplyOptions{}); err == nil {
		t.Fatal("expected error applying server without credentials")
	}
}
