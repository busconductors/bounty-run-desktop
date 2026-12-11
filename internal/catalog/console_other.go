//go:build !windows

package catalog

import "os/exec"

// HideConsole does nothing: only Windows opens a window for a console program.
func HideConsole(*exec.Cmd) {}
