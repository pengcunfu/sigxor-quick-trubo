package settings

import (
	"os"
	"path/filepath"
	"testing"

	"SigxorVpn/internal/model"
)

// isolate 让测试使用临时数据目录与临时旧目录，避免读写真实用户目录。
func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv(HomeEnv, home)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	docs := t.TempDir()
	old := documentsDirFn
	documentsDirFn = func() (string, error) { return docs, nil }
	t.Cleanup(func() { documentsDirFn = old })
	return home
}

func TestNetworkStoreRoundTrip(t *testing.T) {
	isolate(t)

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
	isolate(t)
	if err := writeFile(NetworkPath(), "{broken"); err != nil {
		t.Fatal(err)
	}
	n := LoadNetwork()
	if n.TunnelCIDR != "10.99.0.0/24" {
		t.Fatalf("invalid json should fall back to defaults, got %+v", n)
	}
}

func TestKnownHostsRoundTrip(t *testing.T) {
	isolate(t)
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

func TestDirDefaultsToDocuments(t *testing.T) {
	t.Setenv(HomeEnv, "")
	t.Setenv("LOCALAPPDATA", t.TempDir())
	docs, err := documentsDir()
	if err != nil || docs == "" {
		t.Skipf("documentsDir unavailable: %v", err)
	}
	want := filepath.Join(docs, "FNSoftware", "SigxorVpn")
	if got := Dir(); got != want {
		t.Fatalf("Dir() = %q, want %q", got, want)
	}
}

func TestLegacyDirsCoverAllLocations(t *testing.T) {
	isolate(t)
	docs, err := documentsDirFn()
	if err != nil {
		t.Fatal(err)
	}
	dirs := LegacyDirs()
	if len(dirs) != 3 {
		t.Fatalf("LegacyDirs() = %v, want 3 directories", dirs)
	}
	want := []string{
		filepath.Join(docs, "FNSoftware", "SigxorQuickTrubo"),
		filepath.Join(docs, "FNSoftware", "quicktrubo"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "quicktrubo"),
	}
	for i := range want {
		if filepath.Clean(dirs[i]) != filepath.Clean(want[i]) {
			t.Fatalf("LegacyDirs()[%d] = %q, want %q", i, dirs[i], want[i])
		}
	}
}

func TestImportLegacyReadOnlyAndIdempotent(t *testing.T) {
	home := isolate(t)
	docs, err := documentsDirFn()
	if err != nil {
		t.Fatal(err)
	}
	legacyNew := filepath.Join(docs, "FNSoftware", "SigxorQuickTrubo")
	legacyDocsOld := filepath.Join(docs, "FNSoftware", "quicktrubo")
	legacyLocal := filepath.Join(os.Getenv("LOCALAPPDATA"), "quicktrubo")

	oldNet := `{"name":"旧组网","tunnelCIDR":"10.99.0.0/24","servers":[{"id":"h1","name":"ali-hk","role":"hub"}],"clients":[]}`
	newTunnel := "[Interface]\n# from SigxorQuickTrubo\n"
	oldTunnel := "[Interface]\n# from quicktrubo\n"
	// 最新旧文档目录：network.json 与 SigxorQuickTrubo.conf 隧道配置
	if err := writeFile(filepath.Join(legacyNew, "network.json"), oldNet); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(legacyNew, "tunnels", "SigxorQuickTrubo.conf"), newTunnel); err != nil {
		t.Fatal(err)
	}
	// 更早的旧文档目录：known_hosts.json
	if err := writeFile(filepath.Join(legacyDocsOld, "known_hosts.json"), `{"entries":{"203.0.113.1:22":"fp"}}`); err != nil {
		t.Fatal(err)
	}
	// 更早的 %LOCALAPPDATA%\quicktrubo：tunnels\quicktrubo.conf
	if err := writeFile(filepath.Join(legacyLocal, "tunnels", "quicktrubo.conf"), oldTunnel); err != nil {
		t.Fatal(err)
	}

	if err := ImportLegacy(); err != nil {
		t.Fatalf("ImportLegacy: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(home, "network.json"))
	if err != nil || string(data) != oldNet {
		t.Fatalf("network.json not imported: %q, %v", data, err)
	}
	if got := LoadKnownHosts().Entries["203.0.113.1:22"]; got != "fp" {
		t.Fatalf("known_hosts.json not imported: %+v", got)
	}
	if data, err := os.ReadFile(filepath.Join(home, "tunnels", ProductName+".conf")); err != nil || string(data) != newTunnel {
		t.Fatalf("tunnel config not migrated to %s.conf from newest legacy dir: %q, %v", ProductName, data, err)
	}
	// 旧目录原样保留（只读导入，不修改、不删除）
	if data, err := os.ReadFile(filepath.Join(legacyNew, "network.json")); err != nil || string(data) != oldNet {
		t.Fatalf("legacy directory modified: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(legacyNew, "tunnels", "SigxorQuickTrubo.conf")); err != nil || string(data) != newTunnel {
		t.Fatalf("legacy tunnel config modified: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(legacyLocal, "tunnels", "quicktrubo.conf")); err != nil || string(data) != oldTunnel {
		t.Fatalf("earlier legacy tunnel config modified: %q, %v", data, err)
	}

	// 幂等：已有目标不被覆盖
	updated := `{"name":"新组网","tunnelCIDR":"10.99.0.0/24","servers":[],"clients":[]}`
	if err := os.WriteFile(filepath.Join(home, "network.json"), []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ImportLegacy(); err != nil {
		t.Fatalf("second ImportLegacy: %v", err)
	}
	data, _ = os.ReadFile(filepath.Join(home, "network.json"))
	if string(data) != updated {
		t.Fatalf("import overwrote existing data: %q", data)
	}
}
