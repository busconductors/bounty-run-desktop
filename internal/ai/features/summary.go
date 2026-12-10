package features

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
)

// Summary tones.
const (
	ToneClient = "client-pentest"
	ToneBounty = "bounty-triage"
)

const (
	summaryFeature = "summary" // ai/summary.json, read by the engine's report
	summaryPrompt  = "summary-v1"
	summaryTokens  = 4096
	maxField       = 200
	// listCap leaves a list room for its omitted-count line inside one block.
	listCap = ai.UntrustedCap - 256
)

var toneGuides = map[string]string{
	ToneClient: "Write for the client of a client penetration test: executives and engineering leads. " +
		"Plain, measured language about business impact and what to fix first.",
	ToneBounty: "Write for bug-bounty triage: the researcher's own working summary. " +
		"Terse and technical, saying which candidates are worth verifying and reporting first.",
}

var summarySchema = json.RawMessage(`{"type":"object","properties":{` +
	`"paragraphs":{"type":"array","items":{"type":"string"},"minItems":3,"maxItems":6},` +
	`"top_risks":{"type":"array","items":{"type":"string"},"minItems":3,"maxItems":3},` +
	`"tone":{"type":"string","enum":["client-pentest","bounty-triage"]}},` +
	`"required":["paragraphs","top_risks","tone"],"additionalProperties":false}`)

const summarySystem = "You draft the executive summary of a security reconnaissance report from scan metadata. " +
	"The entries are unverified scanner candidates, not confirmed vulnerabilities: say so, and never invent " +
	"findings, exploitation, impact or counts that the data does not show. Stages listed as skipped were not " +
	"run, so claim nothing about what they cover. Give 3 to 6 paragraphs of plain text without markdown, and " +
	"exactly 3 top risks, each one sentence; with few or no findings, name coverage gaps or residual risks. " +
	ai.UntrustedNotice

// Summary is the model's draft.
type Summary struct {
	Paragraphs []string `json:"paragraphs"`
	TopRisks   []string `json:"top_risks"`
	Tone       string   `json:"tone"`
}

// SummaryResult is a draft and where it came from.
type SummaryResult struct {
	Summary
	Cached   bool   `json:"cached"`
	Model    string `json:"model"`
	Provider string `json:"provider"`
}

type scanFinding struct {
	Severity string `json:"severity"`
	Template string `json:"template"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	URL      string `json:"url"`
}

// scanState is the part of run_state.json that may leave the machine. Members
// not listed here (evidence, requests, responses) are never decoded.
type scanState struct {
	Target string   `json:"target"`
	Subs   []string `json:"subs"`
	Rows   []struct {
		Status     any  `json:"status"`
		Cloudflare bool `json:"cloudflare"`
	} `json:"rows"`
	CF struct {
		Cloudflare bool `json:"cloudflare"`
	} `json:"cf"`
	Origins []struct {
		Tier string `json:"tier"`
	} `json:"origins"`
	Findings   []scanFinding `json:"findings"`
	Content    []any         `json:"content"`
	Skip       []string      `json:"skip"`
	DurationS  float64       `json:"duration_s"`
	Client     string        `json:"client"`
	Engagement string        `json:"engagement"`
	PreparedBy string        `json:"prepared_by"`
	Team       string        `json:"team"`
}

type scanCluster struct {
	FPs      []string `json:"fps"`
	Title    string   `json:"title"`
	Template string   `json:"template"`
	Severity string   `json:"severity"`
	Hosts    []string `json:"hosts"`
}

func readState(runDir string) (scanState, error) {
	var st scanState
	b, err := os.ReadFile(filepath.Join(runDir, "run_state.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return st, errors.New("this run has no run_state.json: it has not finished, or it predates report regeneration")
	}
	if err != nil {
		return st, fmt.Errorf("read run_state.json: %w", err)
	}
	var head struct {
		V int `json:"v"`
	}
	if err := json.Unmarshal(b, &head); err != nil || head.V != 1 {
		return st, errors.New("run_state.json is not readable by this version")
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("run_state.json: %w", err)
	}
	return st, nil
}

// readClusters returns clusters.json, or nothing when absent or unreadable.
func readClusters(runDir string) []scanCluster {
	b, err := os.ReadFile(filepath.Join(runDir, "clusters.json"))
	if err != nil {
		return nil
	}
	var doc struct {
		V        int           `json:"v"`
		Clusters []scanCluster `json:"clusters"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.V != 1 {
		return nil
	}
	return doc.Clusters
}

var severities = []string{"critical", "high", "medium", "low", "info", "unknown"}

func severityRank(s string) int {
	if i := slices.Index(severities, s); i >= 0 {
		return i
	}
	return len(severities)
}

// candidates dedupes as the engine does and sorts the most severe first.
func candidates(findings []scanFinding) []scanFinding {
	seen := map[[3]string]bool{}
	var out []scanFinding
	for _, f := range findings {
		key := [3]string{f.Template, f.Host, f.URL}
		if seen[key] {
			continue
		}
		seen[key] = true
		f.Severity = strings.ToLower(strings.TrimSpace(f.Severity))
		if f.Severity == "" {
			f.Severity = "unknown"
		}
		out = append(out, f)
	}
	slices.SortStableFunc(out, func(a, b scanFinding) int { return severityRank(a.Severity) - severityRank(b.Severity) })
	return out
}

// listed joins whole lines up to listCap and says how many were left out.
func listed(lines []string) string {
	var b strings.Builder
	for i, l := range lines {
		if b.Len()+len(l)+1 > listCap {
			fmt.Fprintf(&b, "(%d more not listed)", len(lines)-i)
			break
		}
		b.WriteString(l + "\n")
	}
	return b.String()
}

func row(fields ...string) string {
	for i, f := range fields {
		fields[i] = clip(oneLine(f), maxField)
	}
	return strings.Join(fields, " | ")
}

// summaryInput is the user message: metrics, cover fields, candidates and
// clusters, all as untrusted data.
func summaryInput(st scanState, clusters []scanCluster, tone string) (string, error) {
	found := candidates(st.Findings)
	bySeverity := map[string]int{}
	lines := make([]string, len(found))
	for i, f := range found {
		bySeverity[f.Severity]++
		lines[i] = row(f.Severity, f.Template, f.Name, f.Host, bareURL(f.URL))
	}
	live, fronted := 0, 0
	for _, r := range st.Rows {
		if r.Status == nil || r.Status == "" || r.Status == float64(0) || r.Status == false {
			continue
		}
		live++
		if r.Cloudflare {
			fronted++
		}
	}
	tiers := map[string]int{}
	for _, o := range st.Origins {
		if o.Tier != "" {
			tiers[o.Tier]++
		}
	}
	metrics, err := json.MarshalIndent(map[string]any{
		"target": st.Target, "duration_seconds": st.DurationS,
		"subdomains": len(st.Subs), "live_hosts": live,
		"cloudflare_on_target": st.CF.Cloudflare, "cloudflare_fronted_hosts": fronted,
		"origin_candidates": len(st.Origins), "origin_tiers": tiers,
		"content_paths_discovered": len(st.Content),
		"unique_findings":          len(found), "by_severity": bySeverity,
		"skipped_stages": append([]string{}, st.Skip...),
	}, "", " ")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(toneGuides[tone] + " Set tone to " + tone + ".\n\n")
	b.WriteString("Run metrics:\n" + ai.Untrusted("metrics", string(metrics)))
	var cover []string
	for _, f := range [][2]string{{"client", st.Client}, {"engagement", st.Engagement}, {"prepared by", st.PreparedBy}, {"team", st.Team}} {
		if strings.TrimSpace(f[1]) != "" {
			cover = append(cover, f[0]+": "+clip(oneLine(f[1]), maxField))
		}
	}
	if len(cover) > 0 {
		b.WriteString("\n\nCover fields:\n" + ai.Untrusted("cover", strings.Join(cover, "\n")))
	}
	if len(lines) > 0 {
		b.WriteString("\n\nFinding candidates (severity | template | name | host | url):\n" + ai.Untrusted("candidates", listed(lines)))
	}
	if len(clusters) > 0 {
		rows := make([]string, len(clusters))
		for i, c := range clusters {
			rows[i] = row(c.Severity, c.Title, c.Template, fmt.Sprintf("%d hosts", len(c.Hosts)))
		}
		b.WriteString("\n\nClusters sharing a root cause (severity | title | template | spread):\n" + ai.Untrusted("clusters", listed(rows)))
	}
	return b.String(), nil
}

func decodeSummary(raw json.RawMessage, s *Summary) error {
	*s = Summary{}
	if err := json.Unmarshal(raw, s); err != nil {
		return err
	}
	if err := filled("paragraphs", s.Paragraphs, 3, 6); err != nil {
		return err
	}
	return filled("top_risks", s.TopRisks, 3, 3)
}

// DraftSummary drafts the run's executive summary in the given tone and writes
// ai/summary.json, which the engine's report renders on its next regeneration.
// The same input, prompt and model is answered from the sidecar.
func DraftSummary(ctx context.Context, env Env, tone string) (SummaryResult, error) {
	res := SummaryResult{Model: env.Model, Provider: env.Provider}
	if toneGuides[tone] == "" {
		return res, fmt.Errorf("unknown summary tone %q", tone)
	}
	if err := ai.Authorize(env.RunDir, env.Policy, false); err != nil {
		return res, err
	}
	st, err := readState(env.RunDir)
	if err != nil {
		return res, err
	}
	input, err := summaryInput(st, readClusters(env.RunDir), tone)
	if err != nil {
		return res, err
	}
	sidecar, err := ai.NewSidecar(env.RunDir, summaryFeature)
	if err != nil {
		return res, err
	}
	sum := sha256.Sum256([]byte(summarySystem + "\x00" + input))
	id := hex.EncodeToString(sum[:])
	key := ai.CacheKey{PromptVersion: summaryPrompt, Model: env.Model, Provider: env.Provider}
	raw, ok, err := sidecar.Get(id, key)
	if err != nil {
		return res, err
	}
	res.Cached = ok && decodeSummary(raw, &res.Summary) == nil
	if !res.Cached {
		raw, err = env.call(ctx, ai.Request{
			System:    summarySystem,
			Messages:  []ai.Message{{Role: "user", Content: input}},
			Schema:    summarySchema,
			MaxTokens: summaryTokens,
		}, func(raw json.RawMessage) error { return decodeSummary(raw, &res.Summary) })
		if err != nil {
			return res, err
		}
	}
	// The tone asked for, whatever the model echoed.
	res.Tone = tone
	// Written on a cache hit too: the report shows the last draft asked for.
	return res, sidecar.PutTop(id, key, raw, map[string]any{
		"paragraphs": res.Paragraphs, "top_risks": res.TopRisks, "tone": res.Tone,
	})
}
