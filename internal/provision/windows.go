package provision

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"

	"SigxorVpn/internal/model"
	"SigxorVpn/internal/sshx"
	"SigxorVpn/internal/wg"
)

// WindowsStep 是 Windows 节点部署脚本输出的一条步骤结果。
type WindowsStep struct {
	Key     string
	State   string
	Message string
}

const winStepPrefix = "@@SIGXORVPN_STEP|"

// ParseWindowsSteps 解析部署脚本中的步骤标记行，并返回剩余日志。
func ParseWindowsSteps(output string) ([]WindowsStep, string) {
	var steps []WindowsStep
	var logs []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if rest, ok := strings.CutPrefix(line, winStepPrefix); ok {
			parts := strings.SplitN(rest, "|", 3)
			if len(parts) < 2 {
				continue
			}
			st := WindowsStep{Key: parts[0], State: parts[1]}
			if len(parts) == 3 {
				st.Message = parts[2]
			}
			steps = append(steps, st)
			continue
		}
		if line != "" {
			logs = append(logs, line)
		}
	}
	return steps, strings.Join(logs, "\n")
}

// BuildWindowsDeployScript 生成 Windows 节点的 PowerShell 部署脚本。
// 脚本通过 `@@SIGXORVPN_STEP|key|state|message` 行回报每一步结果。
func BuildWindowsDeployScript(srv *model.Server, cfgText string) string {
	hubRule := ""
	if srv.Role == model.RoleHub {
		hubRule = fmt.Sprintf("  New-NetFirewallRule -DisplayName 'SigxorVpn-WG-Port' -Direction Inbound -Protocol UDP -LocalPort %d -Action Allow | Out-Null", effectiveWGPort(srv))
	}
	script := `$ErrorActionPreference = 'Continue'
function Step([string]$k, [string]$s, [string]$m) { Write-Output ("@@SIGXORVPN_STEP|" + $k + "|" + $s + "|" + $m) }

Step 'detect' 'running' '正在检测环境...'
$osName = [System.Environment]::OSVersion.VersionString
$wgDir = Join-Path $env:ProgramFiles 'WireGuard'
$wgExe = Join-Path $wgDir 'wireguard.exe'
$wgTool = Join-Path $wgDir 'wg.exe'
Step 'detect' 'ok' ("Windows " + $osName)

if (Test-Path $wgExe) {
  Step 'install' 'skipped' 'WireGuard for Windows 已安装'
} else {
  Step 'install' 'running' '正在下载并安装 WireGuard for Windows...'
  try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    $inst = Join-Path $env:TEMP 'wireguard-installer.exe'
    Invoke-WebRequest -Uri 'https://download.wireguard.com/windows-client/wireguard-installer.exe' -OutFile $inst -UseBasicParsing
    $p = Start-Process -FilePath $inst -ArgumentList '/S' -Wait -PassThru
    if ($p.ExitCode -ne 0) { throw ("安装程序退出码 " + $p.ExitCode) }
    if (-not (Test-Path $wgExe)) { throw '安装完成后仍未找到 wireguard.exe' }
    Step 'install' 'ok' 'WireGuard for Windows 已安装'
  } catch {
    Step 'install' 'failed' ("安装 WireGuard 失败: " + $_.Exception.Message)
    exit 1
  }
}

Step 'sysctl' 'running' '正在开启 IP 转发...'
try {
  Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters' -Name 'IPEnableRouter' -Value 1 -Type DWord
  sc.exe config RemoteAccess start= auto | Out-Null
  Start-Service RemoteAccess -ErrorAction SilentlyContinue
  Step 'sysctl' 'ok' '已开启 IPEnableRouter 与 RemoteAccess 服务'
} catch {
  Step 'sysctl' 'failed' ("开启转发失败: " + $_.Exception.Message)
}

Step 'config' 'running' '正在写入隧道配置...'
$docs = [Environment]::GetFolderPath('MyDocuments')
if ([string]::IsNullOrWhiteSpace($docs)) { $docs = Join-Path $env:USERPROFILE 'Documents' }
$confDir = Join-Path $docs 'FNSoftware\SigxorVpn'
$conf = Join-Path $confDir 'wg0.conf'
try {
  if (-not (Test-Path $confDir)) { New-Item -ItemType Directory -Force -Path $confDir | Out-Null }
  if ((Test-Path $conf) -and -not (Select-String -Path $conf -Pattern 'managed by (SigxorVpn|SigxorQuickTrubo|quicktrubo)' -Quiet)) {
    throw '已存在非本程序管理的 wg0.conf，为避免覆盖已中止'
  }
  [IO.File]::WriteAllBytes($conf, [Convert]::FromBase64String('__CONF_B64__'))
  Step 'config' 'ok' ("配置已写入 " + $conf)
} catch {
  Step 'config' 'failed' ("写入配置失败: " + $_.Exception.Message)
  exit 1
}

Step 'up' 'running' '正在启动隧道...'
try {
  & $wgExe /uninstalltunnelservice wg0 2>$null | Out-Null
  Start-Sleep -Milliseconds 400
  & $wgExe /installtunnelservice $conf
  if ($LASTEXITCODE -ne 0) { throw ("启动隧道失败 (exit " + $LASTEXITCODE + ")") }
  Start-Sleep -Milliseconds 1200
  Step 'up' 'ok' '隧道服务已启动'
} catch {
  Step 'up' 'failed' ("启动隧道失败: " + $_.Exception.Message)
  exit 1
}

Step 'firewall' 'running' '正在配置防火墙...'
try {
  Remove-NetFirewallRule -DisplayName 'SigxorVpn-*' -ErrorAction SilentlyContinue
  Remove-NetFirewallRule -DisplayName 'SigxorQuickTrubo-*' -ErrorAction SilentlyContinue
  Remove-NetFirewallRule -DisplayName 'quicktrubo-*' -ErrorAction SilentlyContinue
__HUB_RULE__
  New-NetFirewallRule -DisplayName 'SigxorVpn-WG0-In' -Direction Inbound -InterfaceAlias 'wg0' -Action Allow -ErrorAction SilentlyContinue | Out-Null
  New-NetFirewallRule -DisplayName 'SigxorVpn-WG0-Out' -Direction Outbound -InterfaceAlias 'wg0' -Action Allow -ErrorAction SilentlyContinue | Out-Null
  Step 'firewall' 'ok' '防火墙规则已配置'
} catch {
  Step 'firewall' 'failed' ("防火墙配置失败: " + $_.Exception.Message)
}

Step 'verify' 'running' '正在验证隧道...'
try {
  $dump = & $wgTool show wg0 dump 2>&1
  if ($LASTEXITCODE -ne 0) { throw ("wg show 失败: " + ($dump | Out-String)) }
  $ip = Get-NetIPAddress -InterfaceAlias 'wg0' -AddressFamily IPv4 -ErrorAction SilentlyContinue | Where-Object { $_.IPAddress -eq '__TUNNEL_IP__' }
  if ($null -eq $ip) { throw ("接口 wg0 未获得地址 __TUNNEL_IP__") }
  Step 'verify' 'ok' ("wg0 已就绪，地址 __TUNNEL_IP__")
} catch {
  Step 'verify' 'failed' ("隧道验证失败: " + $_.Exception.Message)
  exit 1
}
`
	replacer := strings.NewReplacer(
		"__HUB_RULE__", hubRule,
		"__TUNNEL_IP__", srv.TunnelIP,
		"__CONF_B64__", base64.StdEncoding.EncodeToString([]byte(cfgText)),
	)
	return replacer.Replace(script)
}

// WindowsWGCommand 返回 Windows 上查看隧道 dump 的 PowerShell 脚本。
const WindowsWGCommand = `$wg = Join-Path $env:ProgramFiles 'WireGuard\wg.exe'
& $wg show wg0 dump`

// WindowsPingAverageRegex 匹配 Windows ping 输出的平均延迟行（中英文）。
var WindowsPingAverageRegex = regexp.MustCompile(`(?i)(?:Average|平均)\s*=\s*(\d+)\s*ms`)

// WindowsPingTimeRegex 匹配 Windows ping 输出的单次延迟（中英文）。
var WindowsPingTimeRegex = regexp.MustCompile(`(?i)(?:time|时间)\s*[=<]\s*(\d+)\s*ms`)

// ParseWindowsPing 解析 Windows ping 输出，返回 RTT 毫秒数。
func ParseWindowsPing(output string) (int, bool) {
	if m := WindowsPingAverageRegex.FindStringSubmatch(output); len(m) == 2 {
		var v int
		if _, err := fmt.Sscanf(m[1], "%d", &v); err == nil {
			return v, true
		}
	}
	if m := WindowsPingTimeRegex.FindStringSubmatch(output); len(m) == 2 {
		var v int
		if _, err := fmt.Sscanf(m[1], "%d", &v); err == nil {
			return v, true
		}
	}
	return 0, false
}

// PingCommandFor 按节点系统返回 ping 命令。
func PingCommandFor(srv *model.Server, target string, count int) string {
	if srv != nil && srv.IsWindows() {
		if count <= 0 {
			count = 1
		}
		return fmt.Sprintf("ping -n %d -w 2000 %s", count, target)
	}
	return PingCommand(target, count)
}

// deployWindows 部署一台 Windows 节点（本机或经 SSH 的 Windows 服务器）。
func deployWindows(net *model.Network, srv *model.Server, passwordOverride string, cb StepCallback) error {
	report := func(key, state, msg, log string) {
		if cb != nil {
			cb(srv.ID, key, state, msg, log)
		}
	}
	cfgText, err := wg.BuildServerConfig(net, srv)
	if err != nil {
		report("config", "failed", "配置生成失败", err.Error())
		return err
	}
	script := BuildWindowsDeployScript(srv, cfgText)

	var res sshx.Result
	if srv.Local {
		report("ssh", "skipped", "本机节点，无需 SSH", "")
		res, err = runLocalPowerShellElevated(script)
		if err != nil {
			report("detect", "failed", "无法在本机执行 PowerShell", err.Error())
			return err
		}
	} else {
		report("ssh", "running", "正在连接 SSH...", "")
		client, dialErr := sshx.Dial(sshx.OptionsFromServer(*srv, passwordOverride))
		if dialErr != nil {
			report("ssh", "failed", "SSH 连接失败", dialErr.Error())
			return dialErr
		}
		defer client.Close()
		if !client.IsWindows() {
			err := fmt.Errorf("目标 %s 不是 Windows（未检测到 Windows OpenSSH/PowerShell）", srv.SSHHost)
			report("detect", "failed", "目标不是 Windows", err.Error())
			return err
		}
		report("ssh", "ok", "SSH 已连接（Windows）", "")
		res, err = client.RunPowerShell(script)
		if err != nil {
			report("verify", "failed", "远程执行失败", err.Error())
			return err
		}
	}

	steps, logs := ParseWindowsSteps(res.Output)
	failed := false
	lastMsg := ""
	for _, st := range steps {
		log := ""
		if st.State == "failed" {
			log = strings.TrimSpace(res.Output)
			failed = true
			lastMsg = st.Message
		}
		report(st.Key, st.State, st.Message, log)
	}
	if len(steps) == 0 {
		msg := strings.TrimSpace(res.Output)
		if msg == "" {
			msg = fmt.Sprintf("PowerShell 退出码 %d", res.ExitCode)
		}
		report("detect", "failed", "部署脚本未返回步骤结果", msg)
		return fmt.Errorf("Windows 部署失败: %s", msg)
	}
	verified := false
	for _, st := range steps {
		if st.Key == "verify" && st.State == "ok" {
			verified = true
		}
	}
	if !verified && !failed {
		log := logs
		if log == "" {
			log = strings.TrimSpace(res.Output)
		}
		report("verify", "failed", "隧道验证未完成", log)
		return fmt.Errorf("Windows 部署未完成: %s", log)
	}
	if failed || res.ExitCode != 0 {
		if lastMsg == "" {
			lastMsg = fmt.Sprintf("PowerShell 退出码 %d", res.ExitCode)
		}
		return fmt.Errorf("Windows 部署失败: %s", lastMsg)
	}
	return nil
}

// collectStatusWindows 采集 Windows 节点状态。
func collectStatusWindows(srv *model.Server, passwordOverride string) Status {
	st := Status{}
	var dumpOut string
	if srv.Local {
		st.SSHAvailable = true
		if res, err := runLocalPowerShell(WindowsWGCommand); err == nil && res.ExitCode == 0 {
			dumpOut = res.Output
		} else if err != nil {
			st.LastError = err.Error()
		}
		if srv.ProbeIP != "" {
			if rtt, ok := localPing(srv.ProbeIP); ok {
				st.PingOK = true
				st.PingRTTMs = rtt
			}
		}
	} else {
		client, err := sshx.Dial(sshx.OptionsFromServer(*srv, passwordOverride))
		if err != nil {
			st.LastError = err.Error()
			return st
		}
		defer client.Close()
		st.SSHAvailable = true
		if !client.IsWindows() {
			st.LastError = "目标不是 Windows"
			return st
		}
		res, err := client.RunPowerShell(WindowsWGCommand)
		if err != nil {
			st.LastError = err.Error()
			return st
		}
		if res.ExitCode != 0 {
			st.LastError = strings.TrimSpace(res.Output)
			return st
		}
		dumpOut = res.Output
		if srv.ProbeIP != "" {
			pingRes, perr := client.Run(PingCommandFor(srv, srv.ProbeIP, 2))
			if perr == nil && pingRes.ExitCode == 0 {
				if rtt, ok := ParseWindowsPing(pingRes.Output); ok {
					st.PingOK = true
					st.PingRTTMs = rtt
				}
			}
		}
	}
	if strings.TrimSpace(dumpOut) != "" {
		iface, err := ParseWGDump(dumpOut)
		if err != nil {
			st.LastError = err.Error()
		} else {
			st.Dump = iface
			st.WGUp = true
		}
	}
	return st
}
