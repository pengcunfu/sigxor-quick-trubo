package provision

import (
	"strings"
	"testing"

	"quicktrubo/internal/model"
	"quicktrubo/internal/winexec"
)

// TestWindowsScriptSyntax 用 PowerShell 解析器校验生成的部署脚本语法（不执行）。
func TestWindowsScriptSyntax(t *testing.T) {
	srv := model.DefaultServer(model.RoleHub)
	srv.ID = "win"
	srv.OS = model.OSWindows
	srv.TunnelIP = "10.99.0.1"
	srv.WGPort = 51820
	script := BuildWindowsDeployScript(&srv, "# managed by quicktrubo\n[Interface]\n")
	check := "$errs = $null; [void][System.Management.Automation.Language.Parser]::ParseInput(@'\n" + script + "\n'@, [ref]$null, [ref]$errs); if ($errs.Count -gt 0) { $errs | ForEach-Object { Write-Output $_.Message }; exit 1 }"
	res, err := winexec.RunPowerShell(check)
	if err != nil {
		t.Fatalf("RunPowerShell: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("PowerShell syntax errors:\n%s", strings.TrimSpace(res.Output))
	}
}
