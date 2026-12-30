// Package updater 实现 SigxorVpn 的版本检查、更新包下载校验与自更新安装。
//
// 更新清单（latest.json）走 GitHub Releases 的静态地址
// https://github.com/<owner>/<repo>/releases/latest/download/latest.json，
// 不调用 GitHub API，避免匿名调用 60 次/小时的限流。
// 本地联调可用环境变量 SIGXORVPN_UPDATE_MANIFEST 覆盖清单地址。
package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// RepoOwner / RepoName 是开源仓库地址。
	RepoOwner = "pengcunfu"
	RepoName  = "sigxor-vpn"

	// DefaultManifestURL 是更新清单的默认地址（静态跳转，无限流）。
	DefaultManifestURL = "https://github.com/" + RepoOwner + "/" + RepoName + "/releases/latest/download/latest.json"

	// ManifestEnv 可覆盖更新清单地址（本地联调用）。
	ManifestEnv = "SIGXORVPN_UPDATE_MANIFEST"
)

// Manifest 是 latest.json 的结构。
type Manifest struct {
	Version     string `json:"version"`
	PublishedAt string `json:"published_at,omitempty"`
	Notes       string `json:"notes,omitempty"`
	URL         string `json:"url"`
	SHA256      string `json:"sha256"`
}

// Info 是一次版本检查的结果。
type Info struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	HasUpdate      bool   `json:"has_update"`
	Notes          string `json:"notes"`
	PublishedAt    string `json:"published_at"`
	ReleaseURL     string `json:"release_url"`
	URL            string `json:"url"`
	SHA256         string `json:"sha256"`
}

// ProgressFunc 是下载进度回调（已下载字节数、总字节数，总大小未知时为 -1）。
type ProgressFunc func(downloaded, total int64)

// ManifestURL 返回当前生效的更新清单地址。
func ManifestURL() string {
	if v := strings.TrimSpace(os.Getenv(ManifestEnv)); v != "" {
		return v
	}
	return DefaultManifestURL
}

// ReleaseURL 返回指定版本的发布页地址。
func ReleaseURL(version string) string {
	return fmt.Sprintf("https://github.com/%s/%s/releases/tag/v%s", RepoOwner, RepoName, strings.TrimPrefix(version, "v"))
}

// Check 拉取更新清单并与 current 比较。返回的 Info 在无更新时 HasUpdate 为 false。
func Check(current string) (Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	m, err := FetchManifest(ctx)
	if err != nil {
		return Info{}, err
	}
	return Compare(current, m), nil
}

// Compare 用清单与当前版本比较得到检查结果。
func Compare(current string, m Manifest) Info {
	cur := strings.TrimPrefix(strings.TrimSpace(current), "v")
	latest := strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
	return Info{
		CurrentVersion: cur,
		LatestVersion:  latest,
		HasUpdate:      CompareVersions(latest, cur) > 0,
		Notes:          m.Notes,
		PublishedAt:    m.PublishedAt,
		ReleaseURL:     ReleaseURL(latest),
		URL:            strings.TrimSpace(m.URL),
		SHA256:         strings.ToLower(strings.TrimSpace(m.SHA256)),
	}
}

// FetchManifest 下载并解析更新清单。
func FetchManifest(ctx context.Context) (Manifest, error) {
	url := ManifestURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Manifest{}, fmt.Errorf("无法解析更新清单地址：%s", url)
	}
	req.Header.Set("User-Agent", "SigxorVpn-updater")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Manifest{}, fmt.Errorf("无法获取更新清单：%s", url)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Manifest{}, fmt.Errorf("无法获取更新清单：%s（HTTP %d）", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Manifest{}, fmt.Errorf("无法读取更新清单：%s", url)
	}
	m, err := ParseManifest(body)
	if err != nil {
		return Manifest{}, fmt.Errorf("无法解析更新清单：%s（%v）", url, err)
	}
	return m, nil
}

// ParseManifest 解析并校验更新清单。
func ParseManifest(data []byte) (Manifest, error) {
	// 兼容带 UTF-8 BOM 的清单（Windows PowerShell 写文件可能带 BOM）。
	data = []byte(strings.TrimPrefix(string(data), string([]byte{0xEF, 0xBB, 0xBF})))
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, errors.New("不是有效的 JSON")
	}
	m.Version = strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
	if !validVersion(m.Version) {
		return Manifest{}, fmt.Errorf("版本号无效：%q", m.Version)
	}
	m.URL = strings.TrimSpace(m.URL)
	if !isHTTPURL(m.URL) {
		return Manifest{}, errors.New("更新清单缺少有效的 url")
	}
	m.SHA256 = strings.ToLower(strings.TrimSpace(m.SHA256))
	if !validSHA256(m.SHA256) {
		return Manifest{}, errors.New("更新清单缺少有效的 sha256")
	}
	return m, nil
}

func isHTTPURL(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

func validSHA256(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

var versionRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$`)

func validVersion(v string) bool {
	return versionRe.MatchString(v)
}

// CompareVersions 比较两个语义化版本号：a>b 返回 1，a<b 返回 -1，相等返回 0。
// 支持 v 前缀与 -prerelease 后缀（预发布版本低于同号正式版）。
func CompareVersions(a, b string) int {
	a = strings.TrimPrefix(strings.TrimSpace(a), "v")
	b = strings.TrimPrefix(strings.TrimSpace(b), "v")
	ma, preA := splitVersion(a)
	mb, preB := splitVersion(b)
	for i := 0; i < 3; i++ {
		if ma[i] != mb[i] {
			if ma[i] > mb[i] {
				return 1
			}
			return -1
		}
	}
	switch {
	case preA == preB:
		return 0
	case preA == "":
		return 1
	case preB == "":
		return -1
	}
	pa := strings.Split(preA, ".")
	pb := strings.Split(preB, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, errA := strconv.Atoi(pa[i])
		nb, errB := strconv.Atoi(pb[i])
		switch {
		case errA == nil && errB == nil:
			if na > nb {
				return 1
			}
			return -1
		case errA == nil:
			return -1 // 数字标识符低于字母标识符
		case errB == nil:
			return 1
		default:
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	switch {
	case len(pa) > len(pb):
		return 1
	case len(pa) < len(pb):
		return -1
	}
	return 0
}

func splitVersion(v string) ([3]int, string) {
	core, pre := v, ""
	if i := strings.IndexByte(v, '-'); i >= 0 {
		core, pre = v[:i], v[i+1:]
	}
	var out [3]int
	parts := strings.Split(core, ".")
	for i := 0; i < 3 && i < len(parts); i++ {
		n, _ := strconv.Atoi(parts[i])
		out[i] = n
	}
	return out, pre
}

// FileSHA256 计算文件的小写十六进制 SHA-256。
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyFile 校验文件 SHA-256 是否与期望值一致。
func VerifyFile(path, wantSHA256 string) error {
	want := strings.ToLower(strings.TrimSpace(wantSHA256))
	if !validSHA256(want) {
		return errors.New("更新包缺少有效的 SHA256 校验值")
	}
	got, err := FileSHA256(path)
	if err != nil {
		return fmt.Errorf("读取更新包失败：%w", err)
	}
	if got != want {
		return fmt.Errorf("SHA256 校验失败（期望 %s，实际 %s）", want, got)
	}
	return nil
}

// Download 下载更新包到 destDir/name 并做 SHA-256 校验，返回最终文件路径。
// 先写入 .part 临时文件，校验通过后再改名，避免留下半截文件。
func Download(ctx context.Context, url, wantSHA256, destDir, name string, progress ProgressFunc) (string, error) {
	want := strings.ToLower(strings.TrimSpace(wantSHA256))
	if !validSHA256(want) {
		return "", errors.New("更新包缺少有效的 SHA256 校验值")
	}
	if !isHTTPURL(url) {
		return "", errors.New("更新包地址无效")
	}
	if name == "" || strings.ContainsAny(name, `/\`) {
		return "", errors.New("更新包文件名无效")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("创建更新目录失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", errors.New("更新包地址无效")
	}
	req.Header.Set("User-Agent", "SigxorVpn-updater")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载更新失败：HTTP %d", resp.StatusCode)
	}
	dest := filepath.Join(destDir, name)
	part := dest + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", fmt.Errorf("写入更新文件失败：%w", err)
	}
	h := sha256.New()
	total := resp.ContentLength
	var done int64
	buf := make([]byte, 64*1024)
	cleanup := func() {
		f.Close()
		os.Remove(part)
	}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				cleanup()
				return "", fmt.Errorf("写入更新文件失败：%w", werr)
			}
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil {
				progress(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			cleanup()
			return "", fmt.Errorf("下载更新失败：%w", rerr)
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(part)
		return "", fmt.Errorf("写入更新文件失败：%w", err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != want {
		os.Remove(part)
		return "", fmt.Errorf("SHA256 校验失败（期望 %s，实际 %s）", want, got)
	}
	// Windows 上 rename 不会覆盖已存在文件，先删旧目标。
	_ = os.Remove(dest)
	if err := os.Rename(part, dest); err != nil {
		os.Remove(part)
		return "", fmt.Errorf("保存更新文件失败：%w", err)
	}
	return dest, nil
}

// UpdateDir 返回更新包的暂存目录。
func UpdateDir() string {
	return filepath.Join(os.TempDir(), "SigxorVpn-update")
}

// ReadyMarkerPath 返回更新就绪标记文件路径（新版启动成功后写入版本号）。
func ReadyMarkerPath(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "update_ready")
}

// WriteReadyMarker 由新版本启动时调用，写入就绪标记供更新助手确认启动成功。
func WriteReadyMarker(dataDir, version string) error {
	p := ReadyMarkerPath(dataDir)
	if p == "" {
		return nil
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(version+"\n"), 0o644)
}
