//go:build !windows

package catalog

import "os/exec"

// hideConsole does nothing: only Windows opens a window for a console program.
func hideConsole(*exec.Cmd) {}
