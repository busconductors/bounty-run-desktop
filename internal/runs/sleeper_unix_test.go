//go:build !windows

package runs

import (
	"os/exec"
	"syscall"
	"testing"
)

// sleeper is an unstarted long-running process that leads its own group.
func sleeper(*testing.T) *exec.Cmd {
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}
