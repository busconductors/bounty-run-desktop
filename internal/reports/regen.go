package reports

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// Engine runs the engine with args and returns its stdout.
type Engine func(args ...string) ([]byte, error)

// regenMu serialises regeneration: the engine writes fixed temporary names.
var regenMu sync.Mutex

// Regenerate rebuilds the report files of the run in runDir from its saved
// state (no network, no tools) and returns the files written. The caller has
// already validated runDir.
func Regenerate(engine Engine, runDir string) ([]string, error) {
	regenMu.Lock()
	defer regenMu.Unlock()
	out, err := engine("report", runDir, "--json")
	if err != nil {
		return nil, fmt.Errorf("engine report: %w", err)
	}
	var res struct {
		OK      bool     `json:"ok"`
		Outputs []string `json:"outputs"`
	}
	if err := json.Unmarshal(out, &res); err != nil || !res.OK {
		return nil, errors.New("engine report: unexpected output")
	}
	return res.Outputs, nil
}
