package runs

import (
	"os/exec"
	"testing"
)

// sleeper skips the test: it relies on Unix sleep and process groups.
func sleeper(t *testing.T) *exec.Cmd {
	t.Helper()
	t.Skip("needs a Unix sleep process leading its own group")
	return nil
}
