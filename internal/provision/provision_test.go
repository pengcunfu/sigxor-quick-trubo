package provision

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"quicktrubo/internal/model"
	"quicktrubo/internal/wg"
)

func TestParseDetect(t *testing.T) {
	out := strings.Join([]string{
		"OS=Linux",
		"PKG=apt",
		"HAS_WG=1",
		"HAS_WGQUICK=1",
		"HAS_SYSTEMD=1",
		"DEFAULT_IFACE=eth0",
		"UFW=1",
		"FIREWALLD=0",
		"IPTABLES=1",
		"HAS_WGCONF=1",
		"MANAGED=1",
		"",
	}, "\n")
	info := ParseDetect(out)
	if info.OS != "Linux" || info.PkgManager != "apt" || !info.HasWG || !info.HasWgQuick || !info.HasSystemd {
		t.Fatalf("unexpected: %+v", info)
	}
	if info.DefaultIface != "eth0" || !info.UfwActive || info.FirewallD || !info.HasIptables {
		t.Fatalf("unexpected net info: %+v", info)
	}
	if !info.HasWGConf || !info.Managed {
		t.Fatalf("unexpected conf info: %+v", info)
	}
}

func TestInstallCommand(t *testing.T) {
	cases := map[string]string{
		"apt": "wireguard",
		"dnf": "wireguard-tools",
		"yum": "epel-release",
		"apk": "wireguard-tools",
	}
	for pkg, want := range cases {
		cmd, err := InstallCommand(pkg)
		if err != nil {
			t.Errorf("%s: unexpected err %v", pkg, err)
		}
		if !strings.Contains(cmd, want) {
			t.Errorf("%s: command %q should contain %q", pkg, cmd, want)
		}
	}
	if _, err := InstallCommand(""); err == nil {
		t.Fatal("expected error for unknown package manager")
	}
	if _, err := InstallCommand("pacman"); err == nil {
		t.Fatal("expected error for unsupported package manager")
	}
}

func TestUpCommand(t *testing.T) {
	sys := UpCommand(true)
	if !strings.Contains(sys, "systemctl") || !strings.Contains(sys, "wg-quick@wg0") {
		t.Fatalf("systemd up command unexpected: %q", sys)
	}
	noSys := UpCommand(false)
	if !strings.Contains(noSys, "wg-quick up wg0") {
		t.Fatalf("non-systemd up command unexpected: %q", noSys)
	}
}

func TestParsePing(t *testing.T) {
	out := "PING 10.20.0.1 (10.20.0.1) 56(84) bytes of data.\n--- 10.20.0.1 ping statistics ---\n2 packets transmitted, 2 received, 0% packet loss, time 1002ms\nrtt min/avg/max/mdev = 1.123/2.456/3.789/1.333 ms\n"
	rtt, ok := ParsePing(out)
	if !ok || rtt != 2 {
		t.Fatalf("ParsePing = %d, %v; want 2, true", rtt, ok)
	}
	if _, ok := ParsePing("100% packet loss"); ok {
		t.Fatal("expected no RTT on packet loss")
	}
}

func TestParseWGDump(t *testing.T) {
	now := time.Now().Unix()
	out := fmt.Sprintf("LPRIV\tLPUB\t51820\toff\n"+
		"PEERA\tPSKA\t198.51.100.7:51820\t10.99.0.2/32, 10.20.0.0/16\t%d\t1024\t2048\t25\n"+
		"PEERB\tPSKB\t(none)\t10.99.0.3/32\t0\t0\t0\t0\n", now-10)
	iface, err := ParseWGDump(out)
	if err != nil {
		t.Fatalf("ParseWGDump: %v", err)
	}
	if iface.ListenPort != 51820 || iface.PublicKey != "LPUB" || len(iface.Peers) != 2 {
		t.Fatalf("unexpected dump: %+v", iface)
	}
	a := iface.Peers[0]
	if a.PublicKey != "PEERA" || a.Endpoint != "198.51.100.7:51820" || a.RX != 1024 || a.TX != 2048 {
		t.Fatalf("peer A mismatch: %+v", a)
	}
	if !a.Online(time.Now(), 180) {
		t.Fatal("peer A should be online (handshake 10s ago)")
	}
	b := iface.Peers[1]
	if b.Online(time.Now(), 180) {
		t.Fatal("peer B has never handshaked, should be offline")
	}
	if _, err := ParseWGDump(""); err == nil {
		t.Fatal("expected error for empty dump")
	}
}

func TestBuildCommandPlan(t *testing.T) {
	priv, pub, _ := wg.GenerateKeyPair()
	psk, _ := wg.GeneratePresharedKey()
	net := &model.Network{
		TunnelCIDR: "10.99.0.0/24",
		Servers: []model.Server{
			{ID: "h", Name: "hub", Role: model.RoleHub, SSHHost: "203.0.113.1", SSHUser: "root", TunnelIP: "10.99.0.1", PrivateKey: priv, PublicKey: pub, WGPort: 51820, MTU: 1420, LANs: []string{"10.10.0.0/16"}},
			{ID: "s", Name: "spoke", Role: model.RoleSpoke, SSHHost: "198.51.100.7", SSHUser: "root", TunnelIP: "10.99.0.2", PrivateKey: priv, PublicKey: pub, PresharedKey: psk, MTU: 1420, LANs: []string{"10.20.0.0/16"}},
		},
	}
	plan, err := BuildCommandPlan(net, &net.Servers[0])
	if err != nil {
		t.Fatalf("BuildCommandPlan: %v", err)
	}
	if len(plan.Steps) != len(StepKeys) {
		t.Fatalf("plan steps = %d, want %d", len(plan.Steps), len(StepKeys))
	}
	if !strings.Contains(plan.WGConfig, "ListenPort = 51820") {
		t.Fatalf("hub plan config missing ListenPort:\n%s", plan.WGConfig)
	}
	if !strings.Contains(plan.SysctlConf, "ip_forward") {
		t.Fatalf("sysctl conf missing forward:\n%s", plan.SysctlConf)
	}
}
