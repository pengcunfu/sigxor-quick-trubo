package provision

import (
	"os/exec"

	"quicktrubo/internal/sshx"
	"quicktrubo/internal/winexec"
)

// runLocalPowerShell 在本机当前权限下执行 PowerShell 脚本。
func runLocalPowerShell(script string) (sshx.Result, error) {
	res, err := winexec.RunPowerShell(script)
	if err != nil {
		return sshx.Result{ExitCode: -1}, err
	}
	return sshx.Result{ExitCode: res.ExitCode, Output: res.Output}, nil
}

// runLocalPowerShellElevated 在本机以管理员权限执行 PowerShell 脚本（必要时触发 UAC）。
func runLocalPowerShellElevated(script string) (sshx.Result, error) {
	res, err := winexec.RunPowerShellElevated(script)
	if err != nil {
		return sshx.Result{ExitCode: -1}, err
	}
	return sshx.Result{ExitCode: res.ExitCode, Output: res.Output}, nil
}

// localPing 在本机对目标发起 ping，返回 RTT 毫秒数。
func localPing(target string) (int, bool) {
	out, err := exec.Command("ping", "-n", "2", "-w", "2000", target).CombinedOutput()
	if err != nil {
		return 0, false
	}
	return ParseWindowsPing(string(out))
}
