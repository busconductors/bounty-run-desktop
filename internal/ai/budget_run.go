package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// usageName is the file in <run>/ai that records the tokens spent on the run.
const usageName = "usage"

var usageMu sync.Mutex

type usageDoc struct {
	V      int `json:"v"`
	Tokens int `json:"tokens"`
}

func usagePath(runDir string) string { return filepath.Join(runDir, sidecarDir, usageName+".json") }

func readUsage(runDir string) (int, error) {
	b, err := os.ReadFile(usagePath(runDir))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("ai: read token usage: %w", err)
	}
	var doc usageDoc
	if err := json.Unmarshal(b, &doc); err != nil || doc.V != sidecarVersion || doc.Tokens < 0 {
		return 0, errors.New("ai: the token usage record of this run is not readable")
	}
	return doc.Tokens, nil
}

// RunReservation is one call's charge against a run's persisted budget.
type RunReservation struct {
	runDir string
	need   int
}

// ReserveRun charges the estimate for req against the run's cap, or returns a
// *BudgetError. The charge is on disk before it returns.
func ReserveRun(runDir string, cap int, req Request) (*RunReservation, error) {
	usageMu.Lock()
	defer usageMu.Unlock()
	used, err := readUsage(runDir)
	if err != nil {
		return nil, err
	}
	b := NewBudget(cap, used)
	if _, err := b.Reserve(req); err != nil {
		return nil, err
	}
	if err := writeJSON(usagePath(runDir), usageDoc{V: sidecarVersion, Tokens: b.Used()}); err != nil {
		return nil, err
	}
	return &RunReservation{runDir: runDir, need: b.Used() - used}, nil
}

// Settle replaces the estimate with the reported usage; zero usage keeps the
// estimate charged.
func (r *RunReservation) Settle(u Usage) error {
	actual := u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
	if actual <= 0 {
		return nil
	}
	usageMu.Lock()
	defer usageMu.Unlock()
	used, err := readUsage(r.runDir)
	if err != nil {
		return err
	}
	return writeJSON(usagePath(r.runDir), usageDoc{V: sidecarVersion, Tokens: max(0, used+actual-r.need)})
}
