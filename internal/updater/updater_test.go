package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.0.0", "2.0.0", 0},
		{"v2.0.0", "2.0.0", 0},
		{"2.0.1", "2.0.0", 1},
		{"2.0.0", "2.0.1", -1},
		{"2.10.0", "2.2.0", 1},
		{"10.0.0", "2.99.99", 1},
		{"2.0.0-beta.1", "2.0.0", -1},
		{"2.0.0", "2.0.0-beta.1", 1},
		{"2.0.0-beta.2", "2.0.0-beta.1", 1},
		{"2.0.0-beta.10", "2.0.0-beta.2", 1},
		{"2.0.0-alpha", "2.0.0-beta", -1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseManifest(t *testing.T) {
	sum := strings.Repeat("a", 64)
	good := `{"version":"v2.1.0","url":"https://example.com/SigxorVpn.exe","sha256":"` + sum + `","notes":"说明"}`
	m, err := ParseManifest([]byte(good))
	if err != nil {
		t.Fatalf("ParseManifest good: %v", err)
	}
	if m.Version != "2.1.0" {
		t.Errorf("version = %q, want 2.1.0", m.Version)
	}
	if _, err := ParseManifest([]byte(string([]byte{0xEF, 0xBB, 0xBF}) + good)); err != nil {
		t.Errorf("BOM manifest should be accepted: %v", err)
	}

	bad := []string{
		``,
		`not json`,
		`{"version":"","url":"https://example.com/a.exe","sha256":"` + sum + `"}`,
		`{"version":"abc","url":"https://example.com/a.exe","sha256":"` + sum + `"}`,
		`{"version":"2.1.0","url":"ftp://example.com/a.exe","sha256":"` + sum + `"}`,
		`{"version":"2.1.0","url":"https://example.com/a.exe","sha256":"xyz"}`,
		`{"version":"2.1.0","url":"https://example.com/a.exe"}`,
	}
	for _, s := range bad {
		if _, err := ParseManifest([]byte(s)); err == nil {
			t.Errorf("ParseManifest should reject: %s", s)
		}
	}
}

func TestCompare(t *testing.T) {
	sum := strings.Repeat("b", 64)
	m := Manifest{Version: "2.1.0", URL: "https://example.com/a.exe", SHA256: sum, Notes: "notes"}
	if info := Compare("2.0.0", m); !info.HasUpdate || info.LatestVersion != "2.1.0" || info.URL != m.URL || info.SHA256 != sum {
		t.Errorf("unexpected update info: %+v", info)
	}
	if info := Compare("2.1.0", m); info.HasUpdate {
		t.Errorf("same version should not report update: %+v", info)
	}
	if info := Compare("2.2.0", m); info.HasUpdate {
		t.Errorf("newer current should not report update: %+v", info)
	}
	if info := Compare("2.0.0", m); info.ReleaseURL != "https://github.com/pengcunfu/sigxor-vpn/releases/tag/v2.1.0" {
		t.Errorf("release url = %q", info.ReleaseURL)
	}
}

func TestManifestURLOverride(t *testing.T) {
	t.Setenv(ManifestEnv, "https://example.com/custom-latest.json")
	if got := ManifestURL(); got != "https://example.com/custom-latest.json" {
		t.Errorf("ManifestURL = %q", got)
	}
	t.Setenv(ManifestEnv, "")
	if got := ManifestURL(); got != DefaultManifestURL {
		t.Errorf("ManifestURL default = %q", got)
	}
}

func TestDownloadVerify(t *testing.T) {
	payload := []byte("fake-binary-content-1234567890")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	sum := sha256.Sum256(payload)
	good := hex.EncodeToString(sum[:])

	dir := t.TempDir()
	var lastDone, lastTotal int64
	path, err := Download(context.Background(), srv.URL+"/SigxorVpn.exe", good, dir, "SigxorVpn.exe", func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if lastDone != int64(len(payload)) || lastTotal != int64(len(payload)) {
		t.Errorf("progress = %d/%d, want %d/%d", lastDone, lastTotal, len(payload), len(payload))
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(payload) {
		t.Errorf("downloaded content mismatch: %v", err)
	}

	// SHA256 不匹配应报错且不留下目标文件。
	badSum := strings.Repeat("0", 64)
	if _, err := Download(context.Background(), srv.URL+"/SigxorVpn.exe", badSum, dir, "bad.exe", nil); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Errorf("expected SHA256 error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bad.exe")); err == nil {
		t.Errorf("bad.exe should not exist after checksum failure")
	}
}

func TestReadyMarker(t *testing.T) {
	dir := t.TempDir()
	if err := WriteReadyMarker(dir, "2.1.0"); err != nil {
		t.Fatalf("WriteReadyMarker: %v", err)
	}
	got, err := os.ReadFile(ReadyMarkerPath(dir))
	if err != nil || strings.TrimSpace(string(got)) != "2.1.0" {
		t.Errorf("marker = %q, %v", string(got), err)
	}
}
