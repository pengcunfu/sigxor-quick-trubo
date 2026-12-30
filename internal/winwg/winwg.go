// Package winwg 管理本机 Windows 上的 WireGuard 隧道（依赖 WireGuard for Windows）。
package winwg

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"SigxorVpn/internal/model"
	"SigxorVpn/internal/provision"
	"SigxorVpn/internal/settings"
	"SigxorVpn/internal/winexec"
)

// TunnelName 是本机客户端隧道的名称（WireGuard for Windows 服务名 WireGuardTunnel$SigxorVpn）。
const TunnelName = "SigxorVpn"

// LegacyTunnelNames 是改名前的隧道名（由新到旧），仅用于清理旧服务与旧网卡（BRAND-08）。
var LegacyTunnelNames = []string{"SigxorQuickTrubo", "quicktrubo"}

// ErrNotInstalled 表示本机未安装 WireGuard for Windows。
var ErrNotInstalled = fmt.Errorf("未检测到 WireGuard for Windows，请先安装：https://www.wireguard.com/install/")

// ConfigPath 返回本机隧道配置文件的保存路径。
func ConfigPath() string {
	return filepath.Join(settings.Dir(), "tunnels", TunnelName+".conf")
}

// Install 写入本机客户端配置并安装/启动 WireGuard 隧道服务（需要管理员权限，会触发 UAC）。
func Install(confText string) error {
	dir, ok := winexec.FindWireGuard()
	if !ok {
		return ErrNotInstalled
	}
	confPath := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(confPath), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(confPath, []byte(confText), 0o600); err != nil {
		return err
	}
	wgExe := filepath.Join(dir, "wireguard.exe")
	uninstallOld := ""
	for _, name := range append([]string{TunnelName}, LegacyTunnelNames...) {
		uninstallOld += "& $wg /uninstalltunnelservice " + name + " 2>$null | Out-Null\n"
	}
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$wg = '%s'
%sStart-Sleep -Milliseconds 400
& $wg /installtunnelservice '%s'
if ($LASTEXITCODE -ne 0) { throw "启动隧道失败 (exit $LASTEXITCODE)" }
Start-Sleep -Milliseconds 800
`, winexec.QuoteSingle(wgExe), uninstallOld, winexec.QuoteSingle(confPath))
	res, err := winexec.RunPowerShellElevated(script)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("启动隧道失败: %s", strings.TrimSpace(res.Output))
	}
	return nil
}

// Uninstall 停止并移除本机 WireGuard 隧道服务（需要管理员权限，会触发 UAC）。
func Uninstall() error {
	dir, ok := winexec.FindWireGuard()
	if !ok {
		return ErrNotInstalled
	}
	wgExe := filepath.Join(dir, "wireguard.exe")
	names := append([]string{TunnelName}, LegacyTunnelNames...)
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, "'"+winexec.QuoteSingle(name)+"'")
	}
	script := fmt.Sprintf(`$ErrorActionPreference = 'Continue'
$wg = '%s'
$removed = $false
foreach ($n in @(%s)) {
  $svc = Get-Service -Name ('WireGuardTunnel$' + $n) -ErrorAction SilentlyContinue
  if ($null -eq $svc) { continue }
  & $wg /uninstalltunnelservice $n
  if ($LASTEXITCODE -ne 0) { throw ("断开隧道失败 (exit " + $LASTEXITCODE + ")") }
  $removed = $true
}
if (-not $removed) { exit 0 }
`, winexec.QuoteSingle(wgExe), strings.Join(quoted, ", "))
	res, err := winexec.RunPowerShellElevated(script)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("断开隧道失败: %s", strings.TrimSpace(res.Output))
	}
	return nil
}

// Status 采集本机客户端隧道状态（只读，不需要管理员权限；握手信息在可读取时附带）。
func Status() model.LocalStatus {
	st := model.LocalStatus{ConfigPath: ConfigPath()}
	dir, ok := winexec.FindWireGuard()
	if !ok {
		return st
	}
	st.Installed = true

	// 服务与网卡状态（普通权限可查询）
	check := fmt.Sprintf(`$svc = Get-Service -Name 'WireGuardTunnel$%s' -ErrorAction SilentlyContinue
if ($null -ne $svc) { Write-Output ("SERVICE=" + $svc.Status) } else { Write-Output "SERVICE=None" }
$ad = Get-NetAdapter -Name '%s' -ErrorAction SilentlyContinue
if ($null -ne $ad) { Write-Output ("ADAPTER=" + $ad.Status) } else { Write-Output "ADAPTER=None" }`, TunnelName, TunnelName)
	if res, err := winexec.RunPowerShell(check); err == nil {
		for _, line := range strings.Split(res.Output, "\n") {
			line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			if v, ok := strings.CutPrefix(line, "SERVICE="); ok {
				st.Connected = strings.EqualFold(v, "Running")
			}
			if v, ok := strings.CutPrefix(line, "ADAPTER="); ok {
				st.InterfaceUp = strings.EqualFold(v, "Up")
			}
		}
	} else {
		st.LastError = err.Error()
	}

	// 握手与流量：wg show 可能需要管理员权限，失败时忽略（不影响连接状态判断）
	if st.Connected {
		wgTool := filepath.Join(dir, "wg.exe")
		out, err := exec.Command(wgTool, "show", TunnelName, "dump").Output()
		if err == nil {
			if iface, perr := provision.ParseWGDump(string(out)); perr == nil {
				now := time.Now()
				var latest time.Time
				for _, p := range iface.Peers {
					if p.LatestHandshake.After(latest) {
						latest = p.LatestHandshake
					}
					st.RX += p.RX
					st.TX += p.TX
				}
				if !latest.IsZero() {
					st.Handshake = latest.Format(time.RFC3339)
					age := int(now.Sub(latest).Seconds())
					if age < 0 {
						age = 0
					}
					st.HandshakeAgeSec = age
				}
			}
		}
	}
	return st
}
