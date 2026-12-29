package wg

import (
	"encoding/base64"
	"strings"
	"testing"

	"quicktrubo/internal/model"
)

func makeServer(t *testing.T, role model.ServerRole, name, host, tunnelIP string, lans ...string) model.Server {
	t.Helper()
	priv, pub, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	s := model.DefaultServer(role)
	s.ID = name
	s.Name = name
	s.SSHHost = host
	s.SSHUser = "root"
	s.TunnelIP = tunnelIP
	s.PrivateKey = priv
	s.PublicKey = pub
	s.LANs = lans
	if role == model.RoleSpoke {
		psk, err := GeneratePresharedKey()
		if err != nil {
			t.Fatalf("GeneratePresharedKey: %v", err)
		}
		s.PresharedKey = psk
	}
	return s
}

func sampleNetwork(t *testing.T) *model.Network {
	t.Helper()
	hub := makeServer(t, model.RoleHub, "ali-hk", "203.0.113.1", "10.99.0.1", "10.10.0.0/16")
	hub.WGPort = 51820
	a := makeServer(t, model.RoleSpoke, "sh-br", "198.51.100.7", "10.99.0.2", "10.20.0.0/16")
	b := makeServer(t, model.RoleSpoke, "gz-br", "198.51.100.8", "10.99.0.3", "10.30.0.0/16")
	return &model.Network{
		Name:       "test",
		TunnelCIDR: "10.99.0.0/24",
		Servers:    []model.Server{hub, a, b},
	}
}

func TestKeyPairRoundTrip(t *testing.T) {
	priv, pub, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(priv)
	if err != nil || len(raw) != 32 {
		t.Fatalf("private key should be 32 bytes base64, got %q", priv)
	}
	derived, err := PublicKeyOf(priv)
	if err != nil {
		t.Fatalf("PublicKeyOf: %v", err)
	}
	if derived != pub {
		t.Fatalf("derived public key mismatch: %s != %s", derived, pub)
	}
	priv2, pub2, _ := GenerateKeyPair()
	if priv2 == priv || pub2 == pub {
		t.Fatal("generated keys should differ")
	}
}

func TestPublicKeyOfInvalid(t *testing.T) {
	if _, err := PublicKeyOf("not-base64!"); err == nil {
		t.Fatal("expected error for invalid key")
	}
	if _, err := PublicKeyOf(base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Fatal("expected error for short key")
	}
}

func TestBuildHubConfig(t *testing.T) {
	net := sampleNetwork(t)
	cfg, err := BuildHubConfig(net, &net.Servers[0])
	if err != nil {
		t.Fatalf("BuildHubConfig: %v", err)
	}
	mustContain(t, cfg, "# managed by quicktrubo")
	mustContain(t, cfg, "Address = 10.99.0.1/24")
	mustContain(t, cfg, "ListenPort = 51820")
	mustContain(t, cfg, "PrivateKey = "+net.Servers[0].PrivateKey)
	mustContain(t, cfg, "MTU = 1420")
	mustContain(t, cfg, "PostUp = sysctl -w net.ipv4.ip_forward=1")
	mustContain(t, cfg, "PostUp = iptables -I FORWARD -i wg0 -j ACCEPT")
	mustContain(t, cfg, "PostUp = iptables -I FORWARD -o wg0 -j ACCEPT")
	mustContain(t, cfg, "PostDown = iptables -D FORWARD -o wg0 -j ACCEPT")
	mustContain(t, cfg, "PostDown = iptables -D FORWARD -i wg0 -j ACCEPT")
	// 两个 Spoke peer
	mustContain(t, cfg, "# sh-br")
	mustContain(t, cfg, "PublicKey = "+net.Servers[1].PublicKey)
	mustContain(t, cfg, "PresharedKey = "+net.Servers[1].PresharedKey)
	mustContain(t, cfg, "AllowedIPs = 10.99.0.2/32, 10.20.0.0/16")
	mustContain(t, cfg, "AllowedIPs = 10.99.0.3/32, 10.30.0.0/16")
	// Hub 自身不作为 peer
	if strings.Count(cfg, "[Peer]") != 2 {
		t.Fatalf("expected 2 peers, got %d\n%s", strings.Count(cfg, "[Peer]"), cfg)
	}
	if strings.Contains(cfg, "Endpoint") {
		t.Fatalf("hub config should not contain Endpoint:\n%s", cfg)
	}
	if strings.Contains(cfg, "MASQUERADE") {
		t.Fatalf("hub with SNAT off should not have MASQUERADE:\n%s", cfg)
	}
}

func TestBuildHubConfigSNAT(t *testing.T) {
	net := sampleNetwork(t)
	hub := &net.Servers[0]
	hub.SNAT = true
	hub.LANInterface = "eth0"
	cfg, err := BuildHubConfig(net, hub)
	if err != nil {
		t.Fatalf("BuildHubConfig: %v", err)
	}
	// 源网段 = 隧道网段 + 两个 Spoke 内网
	mustContain(t, cfg, "PostUp = iptables -t nat -A POSTROUTING -s 10.99.0.0/24 -o eth0 -j MASQUERADE")
	mustContain(t, cfg, "PostUp = iptables -t nat -A POSTROUTING -s 10.20.0.0/16 -o eth0 -j MASQUERADE")
	mustContain(t, cfg, "PostUp = iptables -t nat -A POSTROUTING -s 10.30.0.0/16 -o eth0 -j MASQUERADE")
	mustContain(t, cfg, "PostDown = iptables -t nat -D POSTROUTING -s 10.20.0.0/16 -o eth0 -j MASQUERADE")
	// Hub 自己的内网不作为 SNAT 源
	if strings.Contains(cfg, "-s 10.10.0.0/16") {
		t.Fatalf("hub LAN should not be a SNAT source on hub:\n%s", cfg)
	}
}

func TestBuildSpokeConfig(t *testing.T) {
	net := sampleNetwork(t)
	cfg, err := BuildSpokeConfig(net, &net.Servers[1])
	if err != nil {
		t.Fatalf("BuildSpokeConfig: %v", err)
	}
	mustContain(t, cfg, "# managed by quicktrubo")
	mustContain(t, cfg, "Address = 10.99.0.2/24")
	mustContain(t, cfg, "PrivateKey = "+net.Servers[1].PrivateKey)
	mustContain(t, cfg, "PublicKey = "+net.Servers[0].PublicKey)
	mustContain(t, cfg, "PresharedKey = "+net.Servers[1].PresharedKey)
	mustContain(t, cfg, "Endpoint = 203.0.113.1:51820")
	// 隧道网段 + Hub 内网 + 其他 Spoke 内网，不含本站内网
	mustContain(t, cfg, "AllowedIPs = 10.99.0.0/24, 10.10.0.0/16, 10.30.0.0/16")
	if strings.Contains(cfg, "10.20.0.0/16") {
		t.Fatalf("spoke config must not include its own LAN:\n%s", cfg)
	}
	mustContain(t, cfg, "PersistentKeepalive = 25")
	if strings.Contains(cfg, "ListenPort") {
		t.Fatalf("spoke should not pin ListenPort:\n%s", cfg)
	}
	if strings.Count(cfg, "[Peer]") != 1 {
		t.Fatalf("spoke should have exactly 1 peer:\n%s", cfg)
	}
}

func TestBuildClientConfig(t *testing.T) {
	net := sampleNetwork(t)
	cl := model.ClientDevice{ID: "c1", Name: "laptop", TunnelIP: "10.99.0.10"}
	cl.PrivateKey, cl.PublicKey, _ = GenerateKeyPair()
	cl.PresharedKey, _ = GeneratePresharedKey()
	net.Clients = []model.ClientDevice{cl}

	cfg, err := BuildClientConfig(net, &net.Clients[0], &net.Servers[0])
	if err != nil {
		t.Fatalf("BuildClientConfig: %v", err)
	}
	mustContain(t, cfg, "Address = 10.99.0.10/24")
	mustContain(t, cfg, "PublicKey = "+net.Servers[0].PublicKey)
	mustContain(t, cfg, "Endpoint = 203.0.113.1:51820")
	mustContain(t, cfg, "AllowedIPs = 10.99.0.0/24, 10.10.0.0/16, 10.20.0.0/16, 10.30.0.0/16")
	mustContain(t, cfg, "PersistentKeepalive = 25")

	// Hub 配置里应包含该客户端 peer
	hubCfg, err := BuildHubConfig(net, &net.Servers[0])
	if err != nil {
		t.Fatalf("BuildHubConfig: %v", err)
	}
	mustContain(t, hubCfg, "# 客户端 laptop")
	mustContain(t, hubCfg, "AllowedIPs = 10.99.0.10/32")
}

func TestBuildSpokeConfigWithoutHub(t *testing.T) {
	net := sampleNetwork(t)
	net.Servers = net.Servers[1:] // 去掉 Hub
	if _, err := BuildSpokeConfig(net, &net.Servers[0]); err == nil {
		t.Fatal("expected error when hub missing")
	}
}

func TestValidate_GoodNetwork(t *testing.T) {
	net := sampleNetwork(t)
	issues := Validate(net)
	if len(issues) != 0 {
		t.Fatalf("expected no issues, got %+v", issues)
	}
}

func TestValidate_Errors(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(net *model.Network)
		want   string
	}{
		{"no hub", func(net *model.Network) {
			net.Servers[0].Role = model.RoleSpoke
		}, "必须有一台角色为 Hub"},
		{"two hubs", func(net *model.Network) {
			net.Servers[1].Role = model.RoleHub
		}, "只能有一台 Hub"},
		{"tunnel ip out of range", func(net *model.Network) {
			net.Servers[0].TunnelIP = "10.88.0.1"
		}, "不在隧道网段"},
		{"duplicate tunnel ip", func(net *model.Network) {
			net.Servers[1].TunnelIP = "10.99.0.1"
		}, "重复"},
		{"network address", func(net *model.Network) {
			net.Servers[1].TunnelIP = "10.99.0.0"
		}, "网络地址"},
		{"lan overlaps tunnel", func(net *model.Network) {
			net.Servers[1].LANs = []string{"10.99.0.0/24"}
		}, "与隧道网段"},
		{"lan overlap between servers", func(net *model.Network) {
			net.Servers[2].LANs = []string{"10.20.1.0/24"}
		}, "重叠"},
		{"bad lan cidr", func(net *model.Network) {
			net.Servers[1].LANs = []string{"10.20.0.1"}
		}, "不是有效的 IPv4 网段"},
		{"default route lan", func(net *model.Network) {
			net.Servers[1].LANs = []string{"0.0.0.0/0"}
		}, "0.0.0.0/0"},
		{"missing ssh host", func(net *model.Network) {
			net.Servers[1].SSHHost = ""
		}, "缺少 SSH 地址"},
		{"missing keys", func(net *model.Network) {
			net.Servers[1].PrivateKey = ""
		}, "缺少 WireGuard 密钥"},
		{"bad tunnel cidr", func(net *model.Network) {
			net.TunnelCIDR = "not-a-cidr"
		}, "不是有效的 IPv4 网段"},
		{"missing tunnel ip", func(net *model.Network) {
			net.Servers[2].TunnelIP = ""
		}, "缺少隧道 IP"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			net := sampleNetwork(t)
			tc.mutate(net)
			issues := Validate(net)
			for _, is := range issues {
				if is.Level == "error" && strings.Contains(is.Message, tc.want) {
					return
				}
			}
			t.Fatalf("expected error containing %q, got %+v", tc.want, issues)
		})
	}
}

func TestValidate_Warnings(t *testing.T) {
	net := sampleNetwork(t)
	net.Servers[0].SSHHost = "192.168.1.10"
	issues := Validate(net)
	found := false
	for _, is := range issues {
		if is.Level == "warning" && strings.Contains(is.Message, "内网地址") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected private-hub warning, got %+v", issues)
	}
}

func TestAutoAssign(t *testing.T) {
	net := &model.Network{
		TunnelCIDR: "10.99.0.0/29",
		Servers: []model.Server{
			{ID: "s1", Role: model.RoleSpoke, Name: "spoke1"},
			{ID: "h", Role: model.RoleHub, Name: "hub", TunnelIP: "10.99.0.1"},
			{ID: "s2", Role: model.RoleSpoke, Name: "spoke2"},
		},
		Clients: []model.ClientDevice{{ID: "c1", Name: "laptop"}},
	}
	if err := AutoAssign(net); err != nil {
		t.Fatalf("AutoAssign: %v", err)
	}
	if net.Servers[0].TunnelIP != "10.99.0.2" {
		t.Fatalf("spoke1 should get first free host .2, got %q", net.Servers[0].TunnelIP)
	}
	if net.Servers[2].TunnelIP != "10.99.0.3" {
		t.Fatalf("spoke2 should get .3, got %q", net.Servers[2].TunnelIP)
	}
	if net.Clients[0].TunnelIP != "10.99.0.4" {
		t.Fatalf("laptop should get .4, got %q", net.Clients[0].TunnelIP)
	}
}

func TestAutoAssignHubFirst(t *testing.T) {
	net := &model.Network{
		TunnelCIDR: "10.99.0.0/24",
		Servers: []model.Server{
			{ID: "s1", Role: model.RoleSpoke, Name: "spoke1"},
			{ID: "h", Role: model.RoleHub, Name: "hub"},
		},
	}
	if err := AutoAssign(net); err != nil {
		t.Fatalf("AutoAssign: %v", err)
	}
	if net.Servers[1].TunnelIP != "10.99.0.1" {
		t.Fatalf("hub should get .1 first, got %q", net.Servers[1].TunnelIP)
	}
	if net.Servers[0].TunnelIP != "10.99.0.2" {
		t.Fatalf("spoke should get .2, got %q", net.Servers[0].TunnelIP)
	}
}

func TestAutoAssignExhausted(t *testing.T) {
	net := &model.Network{
		TunnelCIDR: "10.99.0.0/30", // 仅 2 个可用主机
		Servers: []model.Server{
			{ID: "a", Role: model.RoleHub},
			{ID: "b", Role: model.RoleSpoke},
			{ID: "c", Role: model.RoleSpoke},
		},
	}
	if err := AutoAssign(net); err == nil {
		t.Fatal("expected exhaustion error")
	}
}

func mustContain(t *testing.T, s, sub string) {
	t.Helper()
	if !strings.Contains(s, sub) {
		t.Fatalf("expected to contain %q, got:\n%s", sub, s)
	}
}
