package interconnect

import (
	"strings"
	"testing"

	"quicktrubo/internal/model"
)

func TestSaveLocalWindowsServer(t *testing.T) {
	svc := newTestService(t)
	hub, _ := svc.SaveServer(model.Server{Name: "h", Role: model.RoleHub, SSHHost: "203.0.113.1", SSHUser: "root"})

	// 本机 Windows 作为 Spoke：不需要 SSH 字段
	local, err := svc.SaveServer(model.Server{
		Name: "win-pc", Role: model.RoleSpoke, Local: true,
		LANs: []string{"192.168.50.0/24"},
	})
	if err != nil {
		t.Fatalf("SaveServer local: %v", err)
	}
	if !local.Local || local.OS != model.OSWindows {
		t.Fatalf("local fields not normalized: %+v", local)
	}
	if local.TunnelIP != "10.99.0.2" || local.PrivateKey == "" || local.PresharedKey == "" {
		t.Fatalf("local auto fields missing: %+v", local)
	}
	if issues := svc.Issues(); len(issues) != 0 {
		t.Fatalf("expected valid network with local node, got %+v", issues)
	}

	cfg, err := svc.PreviewConfig(local.ID)
	if err != nil {
		t.Fatalf("PreviewConfig local: %v", err)
	}
	if strings.Contains(cfg, "PostUp") {
		t.Fatalf("windows config should not contain PostUp:\n%s", cfg)
	}

	// 只能有一台本机节点
	if _, err := svc.SaveServer(model.Server{Name: "win2", Role: model.RoleSpoke, Local: true}); err == nil {
		t.Fatal("expected error for second local server")
	}
	_ = hub
}

func TestEnsureLocalClient(t *testing.T) {
	svc := newTestService(t)
	hub, _ := svc.SaveServer(model.Server{Name: "h", Role: model.RoleHub, SSHHost: "203.0.113.1", SSHUser: "root"})
	if svc.LocalClient() != nil {
		t.Fatal("local client should not exist initially")
	}
	c1, err := svc.EnsureLocalClient()
	if err != nil {
		t.Fatalf("EnsureLocalClient: %v", err)
	}
	if !c1.Local || c1.TunnelIP == "" || c1.PrivateKey == "" || c1.PresharedKey == "" {
		t.Fatalf("local client fields missing: %+v", c1)
	}
	c2, err := svc.EnsureLocalClient()
	if err != nil {
		t.Fatalf("EnsureLocalClient again: %v", err)
	}
	if c1.ID != c2.ID {
		t.Fatalf("EnsureLocalClient should be idempotent: %s != %s", c1.ID, c2.ID)
	}
	hubCfg, _ := svc.PreviewConfig(hub.ID)
	if !strings.Contains(hubCfg, "AllowedIPs = "+c1.TunnelIP+"/32") {
		t.Fatalf("hub config missing local client peer:\n%s", hubCfg)
	}
	cfg, err := svc.ExportClientConfig(c1.ID)
	if err != nil {
		t.Fatalf("ExportClientConfig: %v", err)
	}
	if !strings.Contains(cfg, "Endpoint = 203.0.113.1:51820") {
		t.Fatalf("local client config unexpected:\n%s", cfg)
	}
}
