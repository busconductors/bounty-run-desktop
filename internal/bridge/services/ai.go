package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/secrets"
	"github.com/busconductors/bounty-run-desktop/internal/settings"
)

const testTimeout = 60 * time.Second

// testMaxTokens leaves room for models that reason before they answer.
const testMaxTokens = 2048

// AI serves the AI settings panel and the per-run consent toggle. No method
// returns a key.
type AI struct {
	store  *settings.Store
	runDir func(dir string) (string, error)
}

// ProviderInfo describes a provider and whether a key for it is set.
type ProviderInfo struct {
	Provider    string            `json:"provider"`
	Source      secrets.Source    `json:"source"`
	KeyRequired bool              `json:"keyRequired"`
	Notice      string            `json:"notice"`
	Endpoint    string            `json:"endpoint"` // default; empty if the user must supply one
	Model       settings.AIModels `json:"model"`    // defaults
	// KeyringError is set when the keyring could not be read.
	KeyringError string `json:"keyringError"`
}

// KeyStatus reports the provider's defaults and where its key comes from.
func (a *AI) KeyStatus(provider string) ProviderInfo {
	preset, _ := ai.PresetFor(provider)
	fast, prose, critical := ai.DefaultModels(provider)
	info := ProviderInfo{
		Provider: provider, KeyRequired: preset.KeyRequired, Notice: preset.Notice, Endpoint: preset.Endpoint,
		Model: settings.AIModels{Fast: fast, Prose: prose, Critical: critical},
	}
	_, source, err := secrets.Lookup(provider)
	info.Source = source
	if err != nil {
		info.KeyringError = err.Error()
	}
	return info
}

// SetKey stores the provider's key in the OS keyring.
func (a *AI) SetKey(provider, key string) (ProviderInfo, error) {
	if err := secrets.Set(provider, key); err != nil {
		return ProviderInfo{}, err
	}
	return a.KeyStatus(provider), nil
}

// ClearKey removes the provider's key from the OS keyring.
func (a *AI) ClearKey(provider string) (ProviderInfo, error) {
	if err := secrets.Delete(provider); err != nil {
		return ProviderInfo{}, err
	}
	return a.KeyStatus(provider), nil
}

// TestResult reports a successful connection test.
type TestResult struct {
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	InputTokens  int    `json:"inputTokens"`
	OutputTokens int    `json:"outputTokens"`
}

// Test makes one tiny call with the saved settings. It sends no target data,
// so it needs no run consent. The saved settings are used, never an unsaved
// draft, so the caller cannot choose where the stored key is sent.
func (a *AI) Test(ctx context.Context) (TestResult, error) {
	cfg := a.store.Get().AI
	preset, _ := ai.PresetFor(cfg.Provider)
	key, _, err := secrets.Lookup(cfg.Provider)
	if err != nil && preset.KeyRequired {
		return TestResult{}, err
	}
	provider, err := ai.New(ai.Config{Provider: cfg.Provider, Endpoint: cfg.Endpoint, Model: cfg.Model.Fast}, key.Reveal())
	if err != nil {
		return TestResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	raw, usage, err := provider.Complete(ctx, ai.Request{
		System:    "This is a connection test.",
		Messages:  []ai.Message{{Role: "user", Content: "Reply with ok set to true."}},
		Schema:    json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"],"additionalProperties":false}`),
		MaxTokens: testMaxTokens,
	})
	if err != nil {
		return TestResult{}, err
	}
	var out struct {
		OK *bool `json:"ok"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.OK == nil {
		return TestResult{}, errors.New("the model answered, but not in the requested format")
	}
	return TestResult{Provider: cfg.Provider, Model: cfg.Model.Fast, InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens}, nil
}

// ConsentInfo is what the per-run toggle shows.
type ConsentInfo struct {
	Allowed bool `json:"allowed"`
	// Enabled and SendBodies mirror the settings.
	Enabled    bool `json:"enabled"`
	SendBodies bool `json:"sendBodies"`
	// Unredacted means this run's evidence may hold secrets.
	Unredacted    bool   `json:"unredacted"`
	BodiesAllowed bool   `json:"bodiesAllowed"`
	Provider      string `json:"provider"`
	Notice        string `json:"notice"`
}

// Consent returns the AI permissions of the run in dir.
func (a *AI) Consent(dir string) (ConsentInfo, error) {
	dir, err := a.runDir(dir)
	if err != nil {
		return ConsentInfo{}, err
	}
	cfg := a.store.Get().AI
	preset, _ := ai.PresetFor(cfg.Provider)
	allowed, err := ai.ReadConsent(dir)
	if err != nil {
		return ConsentInfo{}, err
	}
	policy := ai.Policy{Enabled: cfg.Enabled, SendBodies: cfg.SendBodies}
	return ConsentInfo{
		Allowed: allowed, Enabled: cfg.Enabled, SendBodies: cfg.SendBodies,
		Unredacted:    ai.UnredactedEvidence(dir),
		BodiesAllowed: ai.Authorize(dir, policy, true) == nil,
		Provider:      cfg.Provider, Notice: preset.Notice,
	}, nil
}

// SetConsent records whether AI may be used on the run in dir.
func (a *AI) SetConsent(dir string, allow bool) (ConsentInfo, error) {
	resolved, err := a.runDir(dir)
	if err != nil {
		return ConsentInfo{}, err
	}
	if err := ai.WriteConsent(resolved, allow); err != nil {
		return ConsentInfo{}, fmt.Errorf("save consent: %w", err)
	}
	return a.Consent(dir)
}
