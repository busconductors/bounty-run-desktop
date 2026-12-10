// Package tracker is a thin wrapper over the engine's `track` subcommand, the
// findings database that remembers statuses across runs. It only exchanges
// JSON and argv with the engine, and never imports Wails.
package tracker

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Engine runs the engine with args and returns its stdout. The engine it runs
// must use the same data directory as the runs (BOUNTY_RUN_DATA).
type Engine func(args ...string) ([]byte, error)

// Statuses are the engine's canonical finding statuses (runner/tracker.py).
var Statuses = []string{"new", "triaged", "submitted", "accepted", "paid", "duplicate", "na"}

// fingerprintRE is the engine's fingerprint shape. Findings are only ever
// addressed by it, never by title.
var fingerprintRE = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Finding is one row of `track list --json`.
type Finding struct {
	Fingerprint string `json:"fingerprint"`
	Domain      string `json:"domain"`
	// Program is only set by an engine that lists the target's program.
	Program   string `json:"program"`
	Title     string `json:"title"`
	Severity  string `json:"severity"`
	URL       string `json:"url"`
	Template  string `json:"template"`
	Status    string `json:"status"`
	Notes     string `json:"notes"`
	FirstSeen string `json:"first_seen"`
	LastSeen  string `json:"last_seen"`
	SeenCount int    `json:"seen_count"`
}

// Client runs tracker commands.
type Client struct{ engine Engine }

// New returns a Client.
func New(engine Engine) *Client { return &Client{engine: engine} }

func checkTarget(target string) error {
	if strings.TrimSpace(target) == "" {
		return errors.New("tracker: no target")
	}
	return nil
}

// List returns the tracked findings of one target.
func (c *Client) List(target string) ([]Finding, error) {
	if err := checkTarget(target); err != nil {
		return nil, err
	}
	out, err := c.engine("track", "list", "--json", "--target="+target)
	if err != nil {
		return nil, fmt.Errorf("tracker list: %w", err)
	}
	var rows []Finding
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, errors.New("tracker list: unexpected output")
	}
	return rows, nil
}

// SetStatus sets the status of the finding fp of target.
func (c *Client) SetStatus(target, fp, status string) error {
	if !slices.Contains(Statuses, status) {
		return fmt.Errorf("tracker: unknown status %q", status)
	}
	return c.update(target, fp, "--status", status)
}

// SetNotes replaces the notes of the finding fp of target.
func (c *Client) SetNotes(target, fp, notes string) error {
	return c.update(target, fp, "--notes="+notes)
}

// update runs `track update` for one finding; flags are what to change.
func (c *Client) update(target, fp string, flags ...string) error {
	if err := checkTarget(target); err != nil {
		return err
	}
	if !fingerprintRE.MatchString(fp) {
		return errors.New("tracker: not a finding fingerprint")
	}
	// The = form keeps a value that starts with a dash from reading as a flag.
	args := append([]string{"track", "update", "--fp", fp, "--target=" + target}, flags...)
	if _, err := c.engine(args...); err != nil {
		return fmt.Errorf("tracker update: %w", err)
	}
	return nil
}
