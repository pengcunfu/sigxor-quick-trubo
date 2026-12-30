package provision

import (
	"encoding/base64"
	"strings"
	"testing"

	"SigxorVpn/internal/model"
)

func TestParseWindowsSteps(t *testing.T) {
	out := strings.Join([]string{
		"some noise",
		"@@SIGXORVPN_STEP|detect|ok|Windows 11",
		"@@SIGXORVPN_STEP|install|skipped|WireGuard for Windows 已安装",
		"@@SIGXORVPN_STEP|verify|failed|隧道验证失败: 未找到 wg0",
		"",
	}, "\r\n")
	steps, logs := ParseWindowsSteps(out)
	if len(steps) != 3 {
		t.Fatalf("expected 3 steps, got %+v", steps)
	}
	if steps[0].Key != "detect" || steps[0].State != "ok" || steps[0].Message != "Windows 11" {
		t.Fatalf("unexpected step[0]: %+v", steps[0])
	}
	if steps[2].State != "failed" || !strings.Contains(steps[2].Message, "wg0") {
		t.Fatalf("unexpected step[2]: %+v", steps[2])
	}
	if logs != "some noise" {
		t.Fatalf("unexpected logs: %q", logs)
	}
}

func TestParseWindowsPing(t *testing.T) {
	cases := map[string]struct {
		rtt int
		ok  bool
	}{
		"    最短 = 10ms，最长 = 12ms，平均 = 11ms":                  {11, true},
		"    Minimum = 10ms, Maximum = 12ms, Average = 11ms": {11, true},
		"来自 10.99.0.1 的回复: 字节=32 时间=12ms TTL=64":             {12, true},
		"Reply from 10.99.0.1: bytes=32 time<1ms TTL=64":     {1, true},
		"请求超时。": {0, false},
	}
	for input, want := range cases {
		rtt, ok := ParseWindowsPing(input)
		if ok != want.ok || (ok && rtt != want.rtt) {
			t.Errorf("ParseWindowsPing(%q) = (%d, %v), want (%d, %v)", input, rtt, ok, want.rtt, want.ok)
		}
	}
}

func TestBuildWindowsDeployScript(t *testing.T) {
	srv := model.DefaultServer(model.RoleHub)
	srv.ID = "local"
	srv.Name = "win-hub"
	srv.Local = true
	srv.OS = model.OSWindows
	srv.TunnelIP = "10.99.0.1"
	srv.WGPort = 51820
	cfg := "# managed by SigxorVpn\n[Interface]\nAddress = 10.99.0.1/24\n"
	script := BuildWindowsDeployScript(&srv, cfg)
	if !strings.Contains(script, base64.StdEncoding.EncodeToString([]byte(cfg))) {
		t.Fatal("script should embed base64 config")
	}
	if !strings.Contains(script, "LocalPort 51820") {
		t.Fatal("hub script should open wireguard UDP port")
	}
	if !strings.Contains(script, "10.99.0.1") {
		t.Fatal("script should verify tunnel IP")
	}
	if strings.Contains(script, "__HUB_RULE__") || strings.Contains(script, "__TUNNEL_IP__") || strings.Contains(script, "__CONF_B64__") {
		t.Fatal("script placeholders not replaced")
	}
	if !strings.Contains(script, "FNSoftware\\SigxorVpn") || strings.Contains(script, "ProgramData") {
		t.Fatal("windows node config should be written under Documents\\FNSoftware\\SigxorVpn")
	}

	spoke := model.DefaultServer(model.RoleSpoke)
	spoke.OS = model.OSWindows
	spoke.TunnelIP = "10.99.0.2"
	spoke.WGPort = 51820
	spokeScript := BuildWindowsDeployScript(&spoke, cfg)
	if strings.Contains(spokeScript, "SigxorVpn-WG-Port") {
		t.Fatal("spoke script should not open inbound UDP port rule")
	}
}

func TestPingCommandFor(t *testing.T) {
	win := model.Server{OS: model.OSWindows}
	if got := PingCommandFor(&win, "10.99.0.1", 3); !strings.Contains(got, "ping -n 3") {
		t.Fatalf("unexpected windows ping command: %q", got)
	}
	linux := model.Server{OS: model.OSLinux}
	if got := PingCommandFor(&linux, "10.99.0.1", 3); !strings.Contains(got, "ping -c 3") {
		t.Fatalf("unexpected linux ping command: %q", got)
	}
}
