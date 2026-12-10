package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/ai/features"
	"github.com/busconductors/bounty-run-desktop/internal/findings"
	"github.com/busconductors/bounty-run-desktop/internal/secrets"
)

// newProvider builds the saved provider for model. The key is read from the
// keyring here, when a request is about to be made, and nowhere else.
func newProvider(id, endpoint, model string) (ai.Provider, error) {
	preset, _ := ai.PresetFor(id)
	key, _, err := secrets.Lookup(id)
	if err != nil && preset.KeyRequired {
		return nil, err
	}
	return ai.New(ai.Config{Provider: id, Endpoint: endpoint, Model: model}, key.Reveal())
}

// DraftSummary drafts the executive summary of the run in dir with the prose
// model, then rebuilds the report so that it shows it.
func (r *Reports) DraftSummary(ctx context.Context, dir, tone string) (features.SummaryResult, error) {
	dir, err := r.runDir(dir)
	if err != nil {
		return features.SummaryResult{}, err
	}
	cfg := r.store.Get().AI
	res, err := features.DraftSummary(ctx, features.Env{
		RunDir: dir, Policy: ai.Policy{Enabled: cfg.Enabled, SendBodies: cfg.SendBodies},
		Provider: cfg.Provider, Model: cfg.Model.Prose, CapTokens: cfg.RunCapTokens,
		Client: func() (ai.Provider, error) { return newProvider(cfg.Provider, cfg.Endpoint, cfg.Model.Prose) },
	}, tone)
	if err != nil {
		return res, err
	}
	_, err = r.Regenerate(dir)
	return res, err
}

// FillNarratives writes the impact and remediation the report of the run in
// dir lacks, with the prose model, then rebuilds the report so that it shows
// them. Only template ids and their nuclei info are sent.
func (r *Reports) FillNarratives(ctx context.Context, dir string) (features.NarrativeResult, error) {
	dir, err := r.runDir(dir)
	if err != nil {
		return features.NarrativeResult{}, err
	}
	// Without it the report cannot be rebuilt, so the text would be paid for
	// and never shown.
	if _, err := os.Stat(filepath.Join(dir, "run_state.json")); err != nil {
		return features.NarrativeResult{}, errors.New("this run has no run_state.json: it has not finished, or it predates report regeneration")
	}
	found, err := findings.New(r.runDir).GetFindings(dir)
	if err != nil {
		return features.NarrativeResult{}, err
	}
	if found.Pending {
		return features.NarrativeResult{}, errors.New("the findings of this run are still being written")
	}
	cfg := r.store.Get().AI
	res, err := features.FillNarratives(ctx, aiEnv(dir, cfg, cfg.Model.Prose), r.root, found.Findings)
	if err != nil {
		return res, err
	}
	_, err = r.Regenerate(dir)
	return res, err
}

// DraftRetest drafts the retest letter over the diff of two runs, given in
// either order, with the prose model, and exports it as Markdown in the newer
// run. Both runs must allow AI. Only the diff is sent.
func (r *Runs) DraftRetest(ctx context.Context, dirA, dirB string) (features.RetestResult, error) {
	older, newer, diff, err := r.diffRuns(dirA, dirB)
	if err != nil {
		return features.RetestResult{}, err
	}
	cfg := r.store.Get().AI
	return features.DraftRetest(ctx, aiEnv(newer, cfg, cfg.Model.Prose), older, diff)
}

// Explain says why a stage of the run in dir (or, with stage "", the whole
// run) failed or came up empty, with the fast model. Only operator data is
// sent: stage results, warnings, the end of engine.log and the tool check.
func (r *Runs) Explain(ctx context.Context, dir, stage string) (features.ExplainResult, error) {
	dir, err := r.svc.RunDir(dir)
	if err != nil {
		return features.ExplainResult{}, err
	}
	cfg := r.store.Get().AI
	in := features.ExplainInput{LogTail: r.svc.EngineLogTail(dir, features.LogTailLines)}
	// The check may be slow or broken; the explanation is still worth having.
	if rep, err := r.doctor(); err == nil {
		in.Doctor = &rep
	}
	return features.Explain(ctx, features.Env{
		RunDir: dir, Policy: ai.Policy{Enabled: cfg.Enabled, SendBodies: cfg.SendBodies},
		Provider: cfg.Provider, Model: cfg.Model.Fast, CapTokens: cfg.RunCapTokens,
		Client: func() (ai.Provider, error) { return newProvider(cfg.Provider, cfg.Endpoint, cfg.Model.Fast) },
	}, stage, in)
}
