package features

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/catalog"
)

const (
	policyTokens = 4096
	// A policy goes in as many untrusted blocks as it needs, up to this: one
	// cut short could lose its out-of-scope list.
	maxPolicyBlocks = 4
	maxPolicy       = maxPolicyBlocks*ai.UntrustedCap - 1024
)

// PolicyStage is one stage a policy may turn off.
type PolicyStage struct{ ID, Title, Tier string }

// PolicyEnv is what reading a policy needs. There is no run yet: asking for it
// is the consent, the budget is the cap for this one request, and nothing is
// written, since a policy may name header values that are credentials.
type PolicyEnv struct {
	Enabled   bool
	Model     string
	CapTokens int
	Client    func() (ai.Provider, error)
}

const policySystem = "You turn the policy of a bug-bounty or testing programme into settings for a security " +
	"scanner. Take only what the policy states; leave a field empty (or 0) when it says nothing about it, and " +
	"when in doubt choose the more restrictive reading.\n" +
	"program_name: the programme's name.\n" +
	"scope_allow and scope_deny: rules in this grammar only: a host (api.example.com), *.example.com (its " +
	"subdomains, not the apex, so list the apex too when it is in scope), a CIDR, or re:<regular expression> " +
	"(an expression containing / is matched against the whole URL, as in re:^https?://example\\.com/admin). " +
	"Never write a bare URL or path. Put everything out of scope in scope_deny.\n" +
	"headers: request headers the policy requires, each as \"Name: value\". Skip one whose value you do not have.\n" +
	"rate_limit: the most requests per second allowed, or 0.\n" +
	"intensity: the most aggressive tier the policy permits: passive (no traffic to the target), active " +
	"(ordinary requests) or intrusive (port scans, fuzzing, injection testing); empty if it does not say.\n" +
	"skip_stages: stages the policy forbids. A ban on denial of service or stress testing means skipping " +
	"stages that send heavy traffic and not choosing intrusive.\n" + ai.UntrustedNotice

func policySchema(stages []PolicyStage) (json.RawMessage, error) {
	ids := make([]string, len(stages))
	for i, s := range stages {
		ids[i] = s.ID
	}
	str := map[string]any{"type": "string"}
	list := map[string]any{"type": "array", "items": str}
	return json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"program_name": str, "scope_allow": list, "scope_deny": list, "headers": list,
			"rate_limit":  map[string]any{"type": "number"},
			"intensity":   map[string]any{"type": "string", "enum": []string{"", "passive", "active", "intrusive"}},
			"skip_stages": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": ids}},
		},
		"required":             []string{"program_name", "scope_allow", "scope_deny", "headers", "rate_limit", "intensity", "skip_stages"},
		"additionalProperties": false,
	})
}

// blocks cuts text into pieces that each fit one untrusted block.
func blocks(text string) []string {
	var out []string
	for len(text) > ai.UntrustedCap {
		cut := ai.UntrustedCap
		for !utf8.RuneStart(text[cut]) {
			cut--
		}
		if line := strings.LastIndexByte(text[:cut], '\n'); line > cut/2 {
			cut = line + 1
		}
		out, text = append(out, text[:cut]), text[cut:]
	}
	return append(out, text)
}

// ParsePolicy reads the pasted policy into a proposed launch patch. The patch
// is not validated: catalog.ValidatePatch does that.
func ParsePolicy(ctx context.Context, env PolicyEnv, text string, stages []PolicyStage) (catalog.Patch, error) {
	var patch catalog.Patch
	if !env.Enabled {
		return patch, ai.ErrDisabled
	}
	text = strings.TrimSpace(strings.ToValidUTF8(text, "�"))
	if text == "" {
		return patch, errors.New("paste the programme policy first")
	}
	if len(text) > maxPolicy {
		return patch, fmt.Errorf("the policy is longer than %d KB: paste its scope and rules sections only", maxPolicy>>10)
	}
	schema, err := policySchema(stages)
	if err != nil {
		return patch, err
	}
	var b strings.Builder
	b.WriteString("Stages (id | tier | name):\n")
	for _, s := range stages {
		b.WriteString(row(s.ID, s.Tier, s.Title) + "\n")
	}
	b.WriteString("\nThe policy:")
	for _, part := range blocks(text) {
		b.WriteString("\n" + ai.Untrusted("program-policy", part))
	}
	req := ai.Request{
		System:    policySystem,
		Messages:  []ai.Message{{Role: "user", Content: b.String()}},
		Schema:    schema,
		Model:     env.Model,
		MaxTokens: policyTokens,
	}
	provider, err := env.Client()
	if err != nil {
		return patch, err
	}
	if _, err := ai.NewBudget(env.CapTokens, 0).Reserve(req); err != nil {
		return patch, err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	raw, _, err := provider.Complete(ctx, req)
	if err != nil {
		return patch, err
	}
	var out struct {
		Program    string   `json:"program_name"`
		ScopeAllow []string `json:"scope_allow"`
		ScopeDeny  []string `json:"scope_deny"`
		Headers    []string `json:"headers"`
		RateLimit  float64  `json:"rate_limit"`
		Intensity  string   `json:"intensity"`
		SkipStages []string `json:"skip_stages"`
	}
	// The decode error is not wrapped: it could quote a value from the policy.
	if json.Unmarshal(raw, &out) != nil {
		return patch, ErrBadAnswer
	}
	return catalog.Patch{
		Program: out.Program, ScopeAllow: out.ScopeAllow, ScopeDeny: out.ScopeDeny, Headers: out.Headers,
		RateLimit: out.RateLimit, Intensity: out.Intensity, SkipStages: out.SkipStages,
	}, nil
}
