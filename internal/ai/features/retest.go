package features

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/runs"
)

const (
	retestFeature = "retest"
	retestPrompt  = "retest-v1"
	retestTokens  = 4096
)

var retestSchema = json.RawMessage(`{"type":"object","properties":{` +
	`"paragraphs":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":8}},` +
	`"required":["paragraphs"],"additionalProperties":false}`)

const retestSystem = "You draft a retest letter to the owner of the assessed system, from the comparison of an " +
	"earlier and a later scan. The entries are unverified scanner candidates, not confirmed vulnerabilities: say " +
	"so. \"Resolved\" only means the later scan did not detect the entry, which is not proof of a fix: never write " +
	"that something was fixed or verified. Invent no finding, test, date or count the data does not show. Give 2 " +
	"to 8 paragraphs of plain text without markdown, salutation or signature; the lists of findings are appended " +
	"to the letter separately, so summarise rather than repeat them. Name a CVE id only if the data names it. " +
	ai.UntrustedNotice

// RetestResult is a letter, and the Markdown file it was exported to.
type RetestResult struct {
	Paragraphs []string `json:"paragraphs"`
	Markdown   string   `json:"markdown"`
	Path       string   `json:"path"`
	Cached     bool     `json:"cached"`
	Model      string   `json:"model"`
	Provider   string   `json:"provider"`
}

type diffBucket struct {
	title   string
	entries []runs.DiffEntry
	changed bool
}

func buckets(d runs.DiffResult) []diffBucket {
	return []diffBucket{
		{title: "New", entries: d.New},
		{title: "Resolved", entries: d.Resolved},
		{title: "Severity changed", entries: d.SeverityChanged, changed: true},
		{title: "Persisting", entries: d.Persisting},
	}
}

func (b diffBucket) severity(e runs.DiffEntry) string {
	if b.changed {
		return e.OldSeverity + " -> " + e.NewSeverity
	}
	if e.Severity == "" {
		return "unknown"
	}
	return e.Severity
}

// retestInput is the user message: the diff and nothing else. URLs lose their
// credentials and query.
func retestInput(d runs.DiffResult) string {
	var counts []string
	var sections strings.Builder
	for _, b := range buckets(d) {
		counts = append(counts, fmt.Sprintf("%s: %d", b.title, len(b.entries)))
		if len(b.entries) == 0 {
			continue
		}
		rows := make([]string, len(b.entries))
		for i, e := range b.entries {
			rows[i] = row(b.severity(e), e.Template, e.Name, e.Host, bareURL(e.URL), e.FirstSeen, e.LastSeen)
		}
		sections.WriteString("\n\n" + b.title + " (severity | template | name | host | url | first seen | last seen):\n" +
			ai.Untrusted(strings.ReplaceAll(strings.ToLower(b.title), " ", "_"), listed(rows)))
	}
	targets := "earlier: " + clip(oneLine(d.TargetA), maxField) + "\nlater: " + clip(oneLine(d.TargetB), maxField)
	return "Draft the retest letter.\n\nCounts: " + strings.Join(counts, ", ") +
		"\n\nTargets:\n" + ai.Untrusted("targets", targets) + sections.String()
}

// plain keeps a scanner or model value on one line and out of HTML.
func plain(s string) string {
	return strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(oneLine(s))
}

// retestLetter renders the model's paragraphs followed by the findings as the
// diff has them, so that the facts do not depend on the model.
func retestLetter(d runs.DiffResult, older, newer string, paragraphs []string) string {
	target := d.TargetB
	if target == "" {
		target = d.TargetA
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Retest letter: %s\n\n_AI suggestion: an unverified draft. Check every claim before sending._\n\n", plain(target))
	fmt.Fprintf(&b, "Runs compared: %s and %s.\n", plain(filepath.Base(older)), plain(filepath.Base(newer)))
	for _, p := range paragraphs {
		fmt.Fprintf(&b, "\n%s\n", plain(p))
	}
	b.WriteString("\n---\n\nResolved means the later run did not detect the entry; that alone does not prove a fix.\n")
	for _, bucket := range buckets(d) {
		fmt.Fprintf(&b, "\n## %s (%d)\n\n", bucket.title, len(bucket.entries))
		for _, e := range bucket.entries {
			name, template := e.Name, " ["+plain(e.Template)+"]"
			if name == "" {
				name, template = e.Template, ""
			}
			where := bareURL(e.URL)
			if where == "" {
				where = e.Host
			}
			// ">" is the arrow of a severity change, not scanner text.
			sev := strings.ReplaceAll(plain(bucket.severity(e)), "-&gt;", "->")
			fmt.Fprintf(&b, "- %s: %s%s %s\n", sev, plain(name), template, plain(where))
		}
	}
	return b.String()
}

// DraftRetest drafts a retest letter for the diff of the run in olderDir and
// the run of env, which holds the result: ai/retest.json and the Markdown
// export. Both runs must allow AI. Only the diff is sent, never evidence.
func DraftRetest(ctx context.Context, env Env, olderDir string, diff runs.DiffResult) (RetestResult, error) {
	res := RetestResult{Model: env.Model, Provider: env.Provider}
	for _, dir := range []string{olderDir, env.RunDir} {
		if err := ai.Authorize(dir, env.Policy, false); err != nil {
			return res, fmt.Errorf("run %s: %w", filepath.Base(dir), err)
		}
	}
	cves := cveSet{}
	total := 0
	for _, b := range buckets(diff) {
		total += len(b.entries)
		for _, e := range b.entries {
			cves.add(e.Template)
			cves.add(e.Name)
		}
	}
	if total == 0 {
		return res, errors.New("neither run has a finding, so there is nothing to report")
	}
	decode := func(raw json.RawMessage) error {
		var doc struct {
			Paragraphs []string `json:"paragraphs"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return err
		}
		for i := range doc.Paragraphs {
			doc.Paragraphs[i] = cves.strip(doc.Paragraphs[i])
		}
		res.Paragraphs = doc.Paragraphs
		return filled("paragraphs", doc.Paragraphs, 2, 8)
	}
	input := retestInput(diff)
	sidecar, err := ai.NewSidecar(env.RunDir, retestFeature)
	if err != nil {
		return res, err
	}
	sum := sha256.Sum256([]byte(retestSystem + "\x00" + input))
	id := hex.EncodeToString(sum[:])
	key := ai.CacheKey{PromptVersion: retestPrompt, Model: env.Model, Provider: env.Provider}
	raw, ok, err := sidecar.Get(id, key)
	if err != nil {
		return res, err
	}
	res.Cached = ok && decode(raw) == nil
	if !res.Cached {
		if _, err := env.call(ctx, ai.Request{
			System:    retestSystem,
			Messages:  []ai.Message{{Role: "user", Content: input}},
			Schema:    retestSchema,
			MaxTokens: retestTokens,
		}, decode); err != nil {
			return res, err
		}
		stored, err := json.Marshal(map[string]any{"paragraphs": res.Paragraphs, "label": narrativeLabel})
		if err != nil {
			return res, err
		}
		if err := sidecar.Put(id, key, stored); err != nil {
			return res, err
		}
	}
	res.Markdown = retestLetter(diff, olderDir, env.RunDir, res.Paragraphs)
	res.Path = filepath.Join(env.RunDir, "ai", retestFeature+"-"+filepath.Base(olderDir)+".md")
	return res, ai.WritePrivate(res.Path, []byte(res.Markdown))
}
