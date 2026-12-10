package ai

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReserveRunPersistsSpendAcrossCalls(t *testing.T) {
	dir := t.TempDir()
	req := Request{Messages: []Message{{Role: "user", Content: "abc"}}, MaxTokens: 100} // estimate 101
	r, err := ReserveRun(dir, 250, req)
	if err != nil {
		t.Fatal(err)
	}
	// The estimate is on disk before the call returns, so a crash keeps it charged.
	if _, err := os.Stat(filepath.Join(dir, "ai", "usage.json")); err != nil {
		t.Fatal(err)
	}
	if err := r.Settle(Usage{InputTokens: 100, OutputTokens: 80}); err != nil {
		t.Fatal(err)
	}
	// 180 used: another estimate of 101 would pass the cap of 250.
	var be *BudgetError
	if _, err := ReserveRun(dir, 250, req); !errors.As(err, &be) || be.Used != 180 {
		t.Fatalf("second call: %v", err)
	}
	if _, err := ReserveRun(dir, 300, req); err != nil {
		t.Fatalf("raised cap: %v", err)
	}
}

func TestReserveRunUnreadableUsageRefuses(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "ai"), 0o700)
	os.WriteFile(filepath.Join(dir, "ai", "usage.json"), []byte("{"), 0o600)
	if _, err := ReserveRun(dir, 1000, Request{}); err == nil {
		t.Fatal("a damaged usage record must not reset the spend")
	}
	if _, err := NewSidecar(dir, "usage"); err == nil {
		t.Fatal("usage is not a feature name")
	}
}
