package runs

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// DiffEntry is one finding in a two-run diff. FirstSeen and LastSeen are set
// when the tracker knows the finding; OldSeverity and NewSeverity only for one
// whose severity changed.
type DiffEntry struct {
	Fingerprint string `json:"fingerprint"`
	Severity    string `json:"severity"`
	Template    string `json:"template"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Host        string `json:"host"`
	FirstSeen   string `json:"first_seen,omitempty"`
	LastSeen    string `json:"last_seen,omitempty"`
	OldSeverity string `json:"old_severity,omitempty"`
	NewSeverity string `json:"new_severity,omitempty"`
}

// DiffResult is what `bounty-run diff --json` reports: run A is the older.
type DiffResult struct {
	TargetA         string      `json:"target_a"`
	TargetB         string      `json:"target_b"`
	New             []DiffEntry `json:"new"`
	Resolved        []DiffEntry `json:"resolved"`
	Persisting      []DiffEntry `json:"persisting"`
	SeverityChanged []DiffEntry `json:"severity_changed"`
}

// compareStamps orders run directory names: <date>-<time>, then the number
// added to a second run of the same second.
func compareStamps(a, b string) int {
	split := func(dir string) (string, int) {
		name := filepath.Base(dir)
		parts := strings.Split(name, "-")
		if len(parts) == 3 {
			if n, err := strconv.Atoi(parts[2]); err == nil {
				return parts[0] + "-" + parts[1], n
			}
		}
		return name, 1
	}
	sa, na := split(a)
	sb, nb := split(b)
	return cmp.Or(strings.Compare(sa, sb), na-nb)
}

// OrderRuns returns two run directories, the older first.
func OrderRuns(a, b string) (older, newer string) {
	if compareStamps(a, b) > 0 {
		return b, a
	}
	return a, b
}

// Diff compares two runs with the engine, which refuses runs of different
// targets. The runs may be given in either order. engine runs the engine with
// args and returns its stdout; the caller has validated both directories.
func Diff(engine func(args ...string) ([]byte, error), dirA, dirB string) (DiffResult, error) {
	var res DiffResult
	if filepath.Clean(dirA) == filepath.Clean(dirB) {
		return res, errors.New("pick two different runs to compare")
	}
	older, newer := OrderRuns(dirA, dirB)
	out, err := engine("diff", older, newer, "--json")
	if err != nil {
		return res, fmt.Errorf("engine diff: %w", err)
	}
	if err := json.Unmarshal(out, &res); err != nil ||
		res.New == nil || res.Resolved == nil || res.Persisting == nil || res.SeverityChanged == nil {
		return DiffResult{}, errors.New("engine diff: unexpected output")
	}
	return res, nil
}
