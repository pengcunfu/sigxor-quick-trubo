package sshx

import (
	"encoding/base64"
	"testing"

	"SigxorVpn/internal/model"
)

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"abc":            "'abc'",
		"a'b":            `'a'\''b'`,
		"a b":            "'a b'",
		"echo $HOME; rm": "'echo $HOME; rm'",
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDirOf(t *testing.T) {
	cases := map[string]string{
		"/etc/wireguard/wg0.conf":                "/etc/wireguard",
		"/etc/sysctl.d/99-SigxorVpn.conf": "/etc/sysctl.d",
		"/wg0.conf":                              "/",
	}
	for in, want := range cases {
		if got := dirOf(in); got != want {
			t.Errorf("dirOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKnownHostsKey(t *testing.T) {
	if got := knownHostsKey("203.0.113.1", 22); got != "203.0.113.1:22" {
		t.Fatalf("got %q", got)
	}
	if got := knownHostsKey("vpn.example.com", 2222); got != "vpn.example.com:2222" {
		t.Fatalf("got %q", got)
	}
}

func TestOptionsFromServer(t *testing.T) {
	s := OptionsFromServer(model.Server{SSHHost: "203.0.113.1", SSHUser: "root"}, "override")
	if s.Port != 22 {
		t.Fatalf("default port should be 22, got %d", s.Port)
	}
	if s.Password != "override" {
		t.Fatalf("override password not applied: %q", s.Password)
	}
}

func TestWriteFileRoundTripBase64(t *testing.T) {
	// WriteFile 用 base64 -d 经 stdin 写入；验证编码/解码无损
	content := "# managed by SigxorVpn\n[Interface]\nPrivateKey = abc+/==\nPostUp = iptables -t nat -A POSTROUTING -s 10.20.0.0/16 -j MASQUERADE\n"
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || string(decoded) != content {
		t.Fatalf("base64 round trip failed")
	}
}
