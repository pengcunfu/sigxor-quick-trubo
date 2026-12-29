package winexec

import (
	"strings"
	"testing"
)

func TestEncodePowerShell(t *testing.T) {
	if got := EncodePowerShell("A"); got != "QQA=" {
		t.Fatalf("EncodePowerShell(\"A\") = %q, want QQA=", got)
	}
}

func TestRunPowerShell(t *testing.T) {
	res, err := RunPowerShell("Write-Output 'quicktrubo-ok'")
	if err != nil {
		t.Fatalf("RunPowerShell: %v", err)
	}
	if res.ExitCode != 0 || !strings.Contains(res.Output, "quicktrubo-ok") {
		t.Fatalf("unexpected result: %+v", res)
	}
	res, err = RunPowerShell("exit 3")
	if err != nil {
		t.Fatalf("RunPowerShell exit: %v", err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("expected exit code 3, got %d", res.ExitCode)
	}
}
