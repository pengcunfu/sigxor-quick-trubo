package wg

import (
	"strings"
	"testing"

	"quicktrubo/internal/model"
)

func TestBuildWindowsServerConfigNoHooks(t *testing.T) {
	net := sampleNetwork(t)
	// 把 Spoke A 改成 Windows 节点
	net.Servers[1].OS = model.OSWindows
	cfg, err := BuildServerConfig(net, &net.Servers[1])
	if err != nil {
		t.Fatalf("BuildServerConfig: %v", err)
	}
	if strings.Contains(cfg, "PostUp") || strings.Contains(cfg, "PostDown") {
		t.Fatalf("windows config should not contain PostUp/PostDown:\n%s", cfg)
	}
	if !strings.Contains(cfg, "Endpoint = 203.0.113.1:51820") || !strings.Contains(cfg, "PersistentKeepalive = 25") {
		t.Fatalf("windows spoke config missing peer fields:\n%s", cfg)
	}
	if !strings.Contains(cfg, "# managed by quicktrubo") {
		t.Fatalf("windows config missing marker:\n%s", cfg)
	}

	// 本机 Windows 作为 Hub
	hub := &net.Servers[0]
	hub.Local = true
	hubCfg, err := BuildServerConfig(net, hub)
	if err != nil {
		t.Fatalf("BuildServerConfig hub: %v", err)
	}
	if strings.Contains(hubCfg, "PostUp") || strings.Contains(hubCfg, "ListenPort = 51820") == false {
		t.Fatalf("windows hub config unexpected:\n%s", hubCfg)
	}
	if !strings.Contains(hubCfg, "AllowedIPs = 10.99.0.2/32, 10.20.0.0/16") {
		t.Fatalf("windows hub should still list peers:\n%s", hubCfg)
	}
}

func TestValidateWindowsAndLocalNodes(t *testing.T) {
	net := sampleNetwork(t)
	hub := &net.Servers[0]
	hub.Local = true
	hub.SSHUser = ""
	hub.SNAT = true
	issues := Validate(net)
	if len(issues) != 1 || issues[0].Level != "warning" {
		t.Fatalf("local hub with SNAT should only warn, got %+v", issues)
	}
	net.Servers[0].SNAT = false
	if issues := Validate(net); len(issues) != 0 {
		t.Fatalf("local hub should be valid without SSH user, got %+v", issues)
	}
	// 本机 Hub 没有公网地址时应报错
	net.Servers[0].SSHHost = ""
	issues = Validate(net)
	if len(issues) != 1 || issues[0].Level != "error" {
		t.Fatalf("local hub without public address should error, got %+v", issues)
	}

	// 两个本机客户端
	net.Clients = []model.ClientDevice{
		{Name: "a", Local: true, TunnelIP: "10.99.0.9", PrivateKey: "x", PublicKey: "y"},
		{Name: "b", Local: true, TunnelIP: "10.99.0.10", PrivateKey: "x", PublicKey: "y"},
	}
	found := false
	for _, is := range Validate(net) {
		if strings.Contains(is.Message, "只能有一个「本机」客户端") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected duplicate local client error")
	}
}
