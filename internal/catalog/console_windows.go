package catalog

import (
	"os/exec"
	"syscall"
)

// createNoWindow is CREATE_NO_WINDOW, which package syscall does not export.
const createNoWindow = 0x08000000

// hideConsole stops a console program started by the app, which has no console
// of its own, from opening a window.
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}
