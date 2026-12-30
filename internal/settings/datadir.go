package settings

import (
	"io"
	"os"
	"path/filepath"
)

// VendorName 是文档目录下的厂商目录名。
const VendorName = "FNSoftware"

// ProductName 是桌面应用标识，也是数据目录名（BRAND-01/BRAND-02）。
const ProductName = "SigxorVpn"

// HomeEnv 覆盖数据目录，供开发调试与独立实例使用。
const HomeEnv = "SIGXORVPN_HOME"

// legacyProductNames 是改名前的旧标识（由新到旧），仅用于只读导入旧数据目录。
// SigxorQuickTrubo 是本次改名前的标识，quicktrubo 是更早的标识（BRAND-08）。
var legacyProductNames = []string{"SigxorQuickTrubo", "quicktrubo"}

// documentsDirFn 便于测试隔离文档目录。
var documentsDirFn = documentsDir

// Dir 返回应用数据目录：文档\FNSoftware\SigxorVpn（DATA-01）。
// 环境变量 SIGXORVPN_HOME 优先；文档目录不可用时退回 ~/Documents。
func Dir() string {
	if v := os.Getenv(HomeEnv); v != "" {
		return v
	}
	docs, err := documentsDirFn()
	if err != nil || docs == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			home = "."
		}
		docs = filepath.Join(home, "Documents")
	}
	return filepath.Join(docs, VendorName, ProductName)
}

// legacyLocalAppDataDir 返回更早版本数据目录：%LOCALAPPDATA%\quicktrubo（只读导入来源）。
func legacyLocalAppDataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.Getenv("APPDATA")
	}
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, "AppData", "Local")
	}
	return filepath.Join(base, "quicktrubo")
}

// LegacyDirs 返回改名前的旧数据目录（只读导入来源，不修改、不删除），按由新到旧顺序：
// 文档\FNSoftware\SigxorQuickTrubo、文档\FNSoftware\quicktrubo 与 %LOCALAPPDATA%\quicktrubo。
func LegacyDirs() []string {
	var dirs []string
	if docs, err := documentsDirFn(); err == nil && docs != "" {
		for _, name := range legacyProductNames {
			dirs = append(dirs, filepath.Join(docs, VendorName, name))
		}
	}
	dirs = append(dirs, legacyLocalAppDataDir())
	return dirs
}

// ImportLegacy 将旧数据目录只读导入当前数据目录（DATA-05/BRAND-08）：
// 只在目标缺失时复制 network.json、known_hosts.json 与 tunnels\；
// 不改动、不删除旧目录；幂等，失败不阻塞启动（由调用方忽略错误）。
func ImportLegacy() error {
	target := Dir()
	var firstErr error
	for _, legacy := range LegacyDirs() {
		if err := importLegacyDir(legacy, target); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func importLegacyDir(legacy, target string) error {
	if filepath.Clean(legacy) == filepath.Clean(target) {
		return nil
	}
	if _, err := os.Stat(legacy); err != nil {
		return nil
	}
	for _, name := range []string{"network.json", "known_hosts.json"} {
		if err := copyFileIfMissing(filepath.Join(legacy, name), filepath.Join(target, name), 0o600); err != nil {
			return err
		}
	}
	if err := copyDirIfMissing(filepath.Join(legacy, "tunnels"), filepath.Join(target, "tunnels")); err != nil {
		return err
	}
	// 旧隧道配置 tunnels\SigxorQuickTrubo.conf、tunnels\quicktrubo.conf 同步导入为新隧道名
	// tunnels\SigxorVpn.conf
	var firstErr error
	for _, name := range legacyProductNames {
		err := copyFileIfMissing(
			filepath.Join(legacy, "tunnels", name+".conf"),
			filepath.Join(target, "tunnels", ProductName+".conf"),
			0o600,
		)
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func copyFileIfMissing(src, dst string, perm os.FileMode) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		if os.IsExist(err) {
			return nil
		}
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	return nil
}

func copyDirIfMissing(srcDir, dstDir string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var firstErr error
	for _, e := range entries {
		src := filepath.Join(srcDir, e.Name())
		dst := filepath.Join(dstDir, e.Name())
		if e.IsDir() {
			if err := copyDirIfMissing(src, dst); err != nil && firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := copyFileIfMissing(src, dst, 0o600); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
