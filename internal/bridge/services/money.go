package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/ai/features"
	"github.com/busconductors/bounty-run-desktop/internal/catalog"
	"github.com/busconductors/bounty-run-desktop/internal/findings"
	"github.com/busconductors/bounty-run-desktop/internal/settings"
	"github.com/busconductors/bounty-run-desktop/internal/tracker"
)

// runTarget is the target the run in dir was tracked under.
func runTarget(dir string) (string, error) {
	for _, name := range []string{"run_state.json", "run.json"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var doc struct {
			Target string `json:"target"`
		}
		if json.Unmarshal(b, &doc) == nil && doc.Target != "" {
			return doc.Target, nil
		}
	}
	return "", errors.New("this run does not record its target")
}

// env is the feature environment of a run for one model.
func aiEnv(dir string, cfg settings.AI, model string) features.Env {
	return features.Env{
		RunDir: dir, Policy: ai.Policy{Enabled: cfg.Enabled, SendBodies: cfg.SendBodies},
		Provider: cfg.Provider, Model: model, CapTokens: cfg.RunCapTokens,
		Client: func() (ai.Provider, error) { return newProvider(cfg.Provider, cfg.Endpoint, model) },
	}
}

// tracked returns the tracker rows of the run's target. They are context only,
// so a run that cannot be looked up has none.
func (f *Findings) tracked(dir string) []tracker.Finding {
	target, err := runTarget(dir)
	if err != nil {
		return nil
	}
	rows, err := f.tracker.List(target)
	if err != nil {
		return nil
	}
	return rows
}

func (f *Findings) finding(dir, fp string) (findings.Finding, error) {
	res, err := f.svc.GetFindings(dir)
	if err != nil {
		return findings.Finding{}, err
	}
	for _, x := range res.Findings {
		if fp != "" && x.Fingerprint == fp {
			return x, nil
		}
	}
	return findings.Finding{}, errors.New("this run has no finding with that fingerprint")
}

// DraftSubmission drafts the bug-bounty submission of one finding. useCritical
// sends a critical or high finding to the critical model; redraft ignores the
// stored draft. Nothing is submitted and no status changes.
func (f *Findings) DraftSubmission(ctx context.Context, dir, fp string, useCritical, redraft bool) (features.SubmissionResult, error) {
	dir, err := f.runDir(dir)
	if err != nil {
		return features.SubmissionResult{}, err
	}
	x, err := f.finding(dir, fp)
	if err != nil {
		return features.SubmissionResult{}, err
	}
	cfg := f.store.Get().AI
	model := features.SubmissionModel(x.Severity, cfg.Model.Prose, cfg.Model.Critical, useCritical)
	return features.DraftSubmission(ctx, aiEnv(dir, cfg, model), x, f.tracked(dir), redraft)
}

// ExportSubmission writes the finding's draft as Markdown in the run directory
// and returns the file's path.
func (f *Findings) ExportSubmission(dir, fp string) (string, error) {
	dir, err := f.runDir(dir)
	if err != nil {
		return "", err
	}
	return features.ExportSubmission(dir, fp)
}

// Triage assesses the run's findings in two passes. Nothing is written to the
// findings or the tracker.
func (f *Findings) Triage(ctx context.Context, dir string) (features.TriageResult, error) {
	dir, err := f.runDir(dir)
	if err != nil {
		return features.TriageResult{}, err
	}
	res, err := f.svc.GetFindings(dir)
	if err != nil {
		return features.TriageResult{}, err
	}
	cfg := f.store.Get().AI
	return features.Triage(ctx, aiEnv(dir, cfg, cfg.Model.Fast), aiEnv(dir, cfg, cfg.Model.Prose),
		res.Findings, f.tracked(dir), 0)
}

// AcceptTriage adds the stored assessment of fp to the finding's tracker
// notes, after what is already there. The status is left as it is.
func (f *Findings) AcceptTriage(dir, fp string) error {
	dir, err := f.runDir(dir)
	if err != nil {
		return err
	}
	note, err := features.TriageNote(dir, fp)
	if err != nil {
		return err
	}
	target, err := runTarget(dir)
	if err != nil {
		return err
	}
	// The old notes must be read first: without them they would be lost.
	rows, err := f.tracker.List(target)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Fingerprint != fp {
			continue
		}
		if strings.Contains(r.Notes, note) {
			return nil
		}
		if r.Notes != "" {
			note = r.Notes + "\n" + note
		}
		return f.tracker.SetNotes(target, fp, note)
	}
	return errors.New("this finding is not in the tracker (was the run launched with tracking off?)")
}

// ParsePolicy reads a pasted programme policy with the prose model and returns
// how it would change r, validated and previewed. Nothing is saved or started,
// and r is not sent to the model.
func (l *Launch) ParsePolicy(ctx context.Context, r catalog.Request, text string) (catalog.PatchResult, error) {
	cfg := l.store.Get().AI
	stages, err := l.cat.Stages()
	if err != nil {
		return catalog.PatchResult{}, err
	}
	// Refuse an unfinished form before anything is sent.
	if _, err := l.cat.Preview(r); err != nil {
		return catalog.PatchResult{}, fmt.Errorf("fill in a valid target and stages first: %w", err)
	}
	list := make([]features.PolicyStage, len(stages))
	for i, s := range stages {
		list[i] = features.PolicyStage{ID: s.ID, Title: s.Title, Tier: s.Tier}
	}
	patch, err := features.ParsePolicy(ctx, features.PolicyEnv{
		Enabled: cfg.Enabled, Model: cfg.Model.Prose, CapTokens: cfg.RunCapTokens,
		Client: func() (ai.Provider, error) { return newProvider(cfg.Provider, cfg.Endpoint, cfg.Model.Prose) },
	}, text, list)
	if err != nil {
		return catalog.PatchResult{}, err
	}
	return l.cat.ValidatePatch(r, patch)
}

// Tracker serves the actions that change the findings tracker. Each one is a
// click of the user's.
type Tracker struct {
	runDir  func(dir string) (string, error)
	tracker *tracker.Client
}

// SetStatus sets the tracker status of the run's finding fp.
func (t *Tracker) SetStatus(dir, fp, status string) error {
	dir, err := t.runDir(dir)
	if err != nil {
		return err
	}
	target, err := runTarget(dir)
	if err != nil {
		return err
	}
	return t.tracker.SetStatus(target, fp, status)
}
