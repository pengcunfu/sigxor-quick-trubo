// Package winexec 封装本机 Windows 上的 PowerShell 执行与 UAC 提权。
package winexec

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// Result 是一次 PowerShell 执行的输出与退出码。
type Result struct {
	ExitCode int
	Output   string
}

// IsElevated 报告当前进程是否已具备管理员权限。
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// EncodePowerShell 把脚本编码为 powershell -EncodedCommand 所需的 Base64（UTF-16LE）。
func EncodePowerShell(script string) string {
	u := utf16.Encode([]rune(script))
	buf := make([]byte, 0, len(u)*2)
	for _, r := range u {
		buf = append(buf, byte(r), byte(r>>8))
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// QuoteSingle 把字符串转义为 PowerShell 单引号字面量内容。
func QuoteSingle(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// RunPowerShell 在当前权限下执行一段 PowerShell 脚本。
func RunPowerShell(script string) (Result, error) {
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", EncodePowerShell(script))
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	res := Result{Output: buf.String()}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
			return res, nil
		}
		return res, fmt.Errorf("执行 PowerShell 失败: %w", err)
	}
	return res, nil
}

// RunPowerShellElevated 以管理员权限执行 PowerShell 脚本。
// 当前进程已提权时直接执行；否则通过 UAC 启动一次提权的 PowerShell 并等待其结束。
// 用户取消 UAC 时返回错误。
func RunPowerShellElevated(script string) (Result, error) {
	if IsElevated() {
		return RunPowerShell(script)
	}
	dir, err := os.MkdirTemp("", "quicktrubo-ps-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)

	inner := filepath.Join(dir, "inner.ps1")
	launcher := filepath.Join(dir, "launcher.ps1")
	outFile := filepath.Join(dir, "out.txt")
	exitFile := filepath.Join(dir, "exit.txt")

	// Windows PowerShell 5.1 读取无 BOM 的 UTF-8 会按 ANSI 解码，中文会乱码，因此写 UTF-8 BOM。
	if err := os.WriteFile(inner, append([]byte{0xEF, 0xBB, 0xBF}, []byte(script)...), 0o600); err != nil {
		return Result{}, err
	}
	launcherScript := fmt.Sprintf(`$ErrorActionPreference = 'Continue'
$out = & powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File '%s' 2>&1 | Out-String
[IO.File]::WriteAllText('%s', $out, [Text.Encoding]::UTF8)
$code = $LASTEXITCODE
if ($null -eq $code) { $code = 0 }
[IO.File]::WriteAllText('%s', [string]$code)
exit $code`, QuoteSingle(inner), QuoteSingle(outFile), QuoteSingle(exitFile))
	if err := os.WriteFile(launcher, append([]byte{0xEF, 0xBB, 0xBF}, []byte(launcherScript)...), 0o600); err != nil {
		return Result{}, err
	}

	start := fmt.Sprintf(`Start-Process -FilePath 'powershell.exe' -ArgumentList '-NoProfile -NonInteractive -ExecutionPolicy Bypass -File "%s"' -Verb RunAs -Wait -WindowStyle Hidden`, strings.ReplaceAll(launcher, `"`, `\"`))
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", start)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if strings.Contains(msg, "取消") || strings.Contains(strings.ToLower(msg), "canceled") || strings.Contains(strings.ToLower(msg), "cancelled") {
			return Result{}, fmt.Errorf("需要管理员权限，UAC 提权已取消")
		}
		return Result{}, fmt.Errorf("UAC 提权失败: %s", msg)
	}

	outBytes, _ := os.ReadFile(outFile)
	exitBytes, _ := os.ReadFile(exitFile)
	code := -1
	if len(exitBytes) > 0 {
		fmt.Sscanf(strings.TrimSpace(string(exitBytes)), "%d", &code)
	}
	return Result{ExitCode: code, Output: string(outBytes)}, nil
}

// FindWireGuard 查找本机安装的 WireGuard for Windows，返回其安装目录。
func FindWireGuard() (string, bool) {
	var candidates []string
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		candidates = append(candidates, filepath.Join(pf, "WireGuard"))
	}
	candidates = append(candidates, `C:\Program Files\WireGuard`)
	seen := map[string]bool{}
	for _, d := range candidates {
		if seen[d] {
			continue
		}
		seen[d] = true
		if _, err := os.Stat(filepath.Join(d, "wireguard.exe")); err == nil {
			return d, true
		}
	}
	if p, err := exec.LookPath("wireguard.exe"); err == nil {
		return filepath.Dir(p), true
	}
	return "", false
}
