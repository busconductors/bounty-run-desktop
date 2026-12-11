package catalog

import (
	"os/exec"
	"testing"
)

func TestHideConsoleSetsCreateNoWindow(t *testing.T) {
	cmd := exec.Command("bounty-run.exe")
	hideConsole(cmd)
	if a := cmd.SysProcAttr; a == nil || a.CreationFlags&createNoWindow == 0 {
		t.Fatalf("SysProcAttr = %+v, want CREATE_NO_WINDOW", a)
	}
}
