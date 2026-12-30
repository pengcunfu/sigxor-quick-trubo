package interconnect

import (
	"strings"
	"testing"

	"SigxorVpn/internal/model"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	t.Setenv("SIGXORVPN_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	return NewService()
}

func TestSaveServerAutoKeysAndIP(t *testing.T) {
	svc := newTestService(t)

	hub, err := svc.SaveServer(model.Server{Name: "ali-hk", Role: model.RoleHub, SSHHost: "203.0.113.1", SSHUser: "root"})
	if err != nil {
		t.Fatalf("SaveServer: %v", err)
	}
	if hub.ID == "" || hub.PrivateKey == "" || hub.PublicKey == "" {
		t.Fatalf("expected generated ID/keys, got %+v", hub)
	}
	if hub.TunnelIP != "10.99.0.1" {
		t.Fatalf("hub should get 10.99.0.1, got %q", hub.TunnelIP)
	}
	if hub.WGPort != 51820 || hub.SSHPort != 22 || hub.MTU != 1420 {
		t.Fatalf("defaults not applied: %+v", hub)
	}

	spoke, err := svc.SaveServer(model.Server{
		Name: "sh-br", Role: model.RoleSpoke, SSHHost: "198.51.100.7", SSHUser: "root",
		LANs: []string{"10.20.0.0/16, 10.21.0.0/16"},
	})
	if err != nil {
		t.Fatalf("SaveServer spoke: %v", err)
	}
	if spoke.TunnelIP != "10.99.0.2" {
		t.Fatalf("spoke should get 10.99.0.2, got %q", spoke.TunnelIP)
	}
	if spoke.PresharedKey == "" {
		t.Fatal("spoke should get generated PSK")
	}
	if len(spoke.LANs) != 2 || spoke.LANs[1] != "10.21.0.0/16" {
		t.Fatalf("LANs not normalized: %+v", spoke.LANs)
	}

	// 更新已有服务器不应重复添加
	hub.Name = "ali-hk-1"
	updated, err := svc.SaveServer(hub)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "ali-hk-1" || updated.PrivateKey != hub.PrivateKey {
		t.Fatalf("update lost fields: %+v", updated)
	}
	if len(svc.Network().Servers) != 2 {
		t.Fatalf("expected 2 servers, got %d", len(svc.Network().Servers))
	}

	// 重新加载（持久化）
	reloaded := NewService()
	if len(reloaded.Network().Servers) != 2 {
		t.Fatalf("persistence failed: %+v", reloaded.Network())
	}
}

func TestSaveServerValidation(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.SaveServer(model.Server{Role: model.RoleHub, SSHHost: "1.2.3.4", SSHUser: "root"}); err == nil {
		t.Fatal("expected error for missing name")
	}
	if _, err := svc.SaveServer(model.Server{Name: "x", Role: "bad", SSHHost: "1.2.3.4", SSHUser: "root"}); err == nil {
		t.Fatal("expected error for bad role")
	}
	if _, err := svc.SaveServer(model.Server{Name: "x", Role: model.RoleHub, SSHUser: "root"}); err == nil {
		t.Fatal("expected error for missing ssh host")
	}
}

func TestDeleteServerAndPreviewConfig(t *testing.T) {
	svc := newTestService(t)
	hub, _ := svc.SaveServer(model.Server{Name: "h", Role: model.RoleHub, SSHHost: "203.0.113.1", SSHUser: "root", LANs: []string{"10.10.0.0/16"}})
	spoke, _ := svc.SaveServer(model.Server{Name: "s", Role: model.RoleSpoke, SSHHost: "198.51.100.7", SSHUser: "root", LANs: []string{"10.20.0.0/16"}})

	cfg, err := svc.PreviewConfig(hub.ID)
	if err != nil {
		t.Fatalf("PreviewConfig: %v", err)
	}
	if !strings.Contains(cfg, "ListenPort = 51820") || !strings.Contains(cfg, "10.20.0.0/16") {
		t.Fatalf("hub config unexpected:\n%s", cfg)
	}
	spokeCfg, err := svc.PreviewConfig(spoke.ID)
	if err != nil {
		t.Fatalf("PreviewConfig spoke: %v", err)
	}
	if !strings.Contains(spokeCfg, "Endpoint = 203.0.113.1:51820") {
		t.Fatalf("spoke config unexpected:\n%s", spokeCfg)
	}

	if err := svc.DeleteServer(spoke.ID); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}
	if len(svc.Network().Servers) != 1 {
		t.Fatalf("expected 1 server after delete")
	}
	if err := svc.DeleteServer("missing"); err == nil {
		t.Fatal("expected error deleting missing server")
	}
}

func TestIssuesAndClients(t *testing.T) {
	svc := newTestService(t)
	hub, _ := svc.SaveServer(model.Server{Name: "h", Role: model.RoleHub, SSHHost: "203.0.113.1", SSHUser: "root"})
	if issues := svc.Issues(); len(issues) != 0 {
		t.Fatalf("single hub should be valid, got %+v", issues)
	}

	client, err := svc.SaveClient(model.ClientDevice{Name: "laptop"})
	if err != nil {
		t.Fatalf("SaveClient: %v", err)
	}
	if client.TunnelIP != "10.99.0.2" || client.PrivateKey == "" || client.PresharedKey == "" {
		t.Fatalf("client auto fields unexpected: %+v", client)
	}
	cfg, err := svc.ExportClientConfig(client.ID)
	if err != nil {
		t.Fatalf("ExportClientConfig: %v", err)
	}
	if !strings.Contains(cfg, "Endpoint = 203.0.113.1:51820") || !strings.Contains(cfg, "10.99.0.2/24") {
		t.Fatalf("client export unexpected:\n%s", cfg)
	}

	// Hub 配置应包含客户端 peer
	hubCfg, _ := svc.PreviewConfig(hub.ID)
	if !strings.Contains(hubCfg, "# 客户端 laptop") {
		t.Fatalf("hub config missing client peer:\n%s", hubCfg)
	}

	if err := svc.DeleteClient(client.ID); err != nil {
		t.Fatalf("DeleteClient: %v", err)
	}
	if _, err := svc.ExportClientConfig(client.ID); err == nil {
		t.Fatal("expected error exporting deleted client")
	}
}

func TestApplyServerMissingCredentials(t *testing.T) {
	svc := newTestService(t)
	srv, _ := svc.SaveServer(model.Server{Name: "h", Role: model.RoleHub, SSHHost: "203.0.113.1", SSHUser: "root"})
	err := svc.ApplyServer(srv.ID, ApplyOptions{})
	if err == nil {
		t.Fatal("expected error when no credentials")
	}
	if !strings.Contains(err.Error(), "SSH") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestApplyAllRejectsInvalidConfig(t *testing.T) {
	svc := newTestService(t)
	// 两台都是 Hub → 校验错误
	svc.SaveServer(model.Server{Name: "h1", Role: model.RoleHub, SSHHost: "203.0.113.1", SSHUser: "root", SSHPassword: "x"})
	svc.SaveServer(model.Server{Name: "h2", Role: model.RoleHub, SSHHost: "203.0.113.2", SSHUser: "root", SSHPassword: "x"})
	if _, err := svc.ApplyAll(ApplyOptions{}); err == nil {
		t.Fatal("expected validation error for two hubs")
	}
}
