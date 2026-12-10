package services

import (
	"context"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/ai/features"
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
