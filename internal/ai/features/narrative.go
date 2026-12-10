package features

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/findings"
)

const (
	overlayFeature  = "narrative"           // <run>/ai/narrative.json, read by the engine's report
	templateFeature = "template-narratives" // <outputs root>/ai/, shared by every run
	narrativePrompt = "narrative-v1"
	narrativeLabel  = "AI suggestion"
	narrativeBatch  = 8
	narrativeTokens = 6144

	maxInfoText = 1000
	maxInfoRefs = 10
)

// The engine's finding categories (runner/categories.py). Each has its own
// report text; metis and nikto are left out because theirs says nothing about
// the particular check.
var (
	coveredPrefixes = []string{
		"missing-security-header:", "insecure-security-header:", "cors-misconfiguration:", "headi:", "nmap:",
		"tech-detect:", "panel:", "waf:", "dork:", "tls:", "san-lead:", "screenshot:", "svc:",
	}
	coveredTemplates = []string{"secret-exposure", "sqlmap-sqli", "api-endpoint"}
)

// needsNarrative reports whether the report has no text of its own about the
// impact and remediation of this template.
func needsNarrative(template string) bool {
	return template != "" && !slices.Contains(coveredTemplates, template) &&
		!slices.ContainsFunc(coveredPrefixes, func(p string) bool { return strings.HasPrefix(template, p) })
}

var narrativeSchema = json.RawMessage(`{"type":"object","properties":{"results":{"type":"array","items":{"type":"object",` +
	`"properties":{"template":{"type":"string"},"description":{"type":"string"},"impact":{"type":"string"},` +
	`"remediation":{"type":"string"}},"required":["template","description","impact","remediation"],` +
	`"additionalProperties":false}}},"required":["results"],"additionalProperties":false}`)

const narrativeSystem = "You write report text for security scanner templates. Each entry is a template id and, " +
	"when the scanner has it, the template's info block. For every entry answer once with that template id: " +
	"description (what the check detects), impact (what the weakness could let an attacker do) and remediation " +
	"(how to fix it), one to three sentences each, in plain text without markdown. The text is reused for every " +
	"host the template matched, so name no host, path, version or result. Use only what the entry says or what " +
	"follows from the named weakness class; word impact as a possibility, not as proven. Return an empty string " +
	"for a field the entry does not give enough to write. Name a CVE id only if the entry names it. " +
	ai.UntrustedNotice

// templateInfo is what is sent about a template: members of the nuclei info
// block that describe the check itself.
type templateInfo struct {
	Name        string   `json:"name,omitempty"`
	Severity    string   `json:"severity,omitempty"`
	Description string   `json:"description,omitempty"`
	Impact      string   `json:"impact,omitempty"`
	Remediation string   `json:"remediation,omitempty"`
	References  []string `json:"references,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	CVE         []string `json:"cve,omitempty"`
	CWE         []string `json:"cwe,omitempty"`
	CVSSScore   any      `json:"cvss_score,omitempty"`
	CVSSVector  string   `json:"cvss_vector,omitempty"`
}

func clipList(list []string) []string {
	list = list[:min(len(list), maxInfoRefs)]
	for i := range list {
		list[i] = clip(list[i], maxField)
	}
	return list
}

// templateInfos reads the info block of each wanted template from the run's
// nuclei output. Nothing else on those lines is decoded.
func templateInfos(runDir string, wanted map[string]bool) map[string]templateInfo {
	out := map[string]templateInfo{}
	paths, _ := filepath.Glob(filepath.Join(runDir, "nuclei*.jsonl"))
	for _, path := range paths {
		eachLine(path, func(line []byte) {
			var j struct {
				Template string `json:"template-id"`
				Info     struct {
					Name           string `json:"name"`
					Severity       string `json:"severity"`
					Description    string `json:"description"`
					Impact         string `json:"impact"`
					Remediation    string `json:"remediation"`
					Reference      any    `json:"reference"`
					Tags           any    `json:"tags"`
					Classification struct {
						CVE     any    `json:"cve-id"`
						CWE     any    `json:"cwe-id"`
						Score   any    `json:"cvss-score"`
						Metrics string `json:"cvss-metrics"`
					} `json:"classification"`
				} `json:"info"`
			}
			if json.Unmarshal(line, &j) != nil || !wanted[j.Template] {
				return
			}
			if _, seen := out[j.Template]; seen {
				return
			}
			i, c := j.Info, j.Info.Classification
			out[j.Template] = templateInfo{
				Name: clip(i.Name, maxField), Severity: clip(i.Severity, maxField),
				Description: clip(i.Description, maxInfoText), Impact: clip(i.Impact, maxInfoText),
				Remediation: clip(i.Remediation, maxInfoText),
				References:  clipList(strList(i.Reference)), Tags: clipList(strList(i.Tags)),
				CVE: clipList(strList(c.CVE)), CWE: clipList(strList(c.CWE)),
				CVSSScore: c.Score, CVSSVector: clip(c.Metrics, maxField),
			}
		})
	}
	return out
}

// cves is the CVE ids the scanner named for the template.
func (i templateInfo) cves(template string) cveSet {
	set := cveSet{}
	for _, s := range slices.Concat([]string{template}, i.CVE, i.References) {
		set.add(s)
	}
	return set
}

// templateText is the model's text about one template, as the cache keeps it.
type templateText struct {
	Description string `json:"description"`
	Impact      string `json:"impact"`
	Remediation string `json:"remediation"`
}

func (t templateText) stripped(cves cveSet) templateText {
	return templateText{cves.strip(t.Description), cves.strip(t.Impact), cves.strip(t.Remediation)}
}

// overlayEntry is one finding's entry in the format the engine's report reads.
type overlayEntry struct {
	Description string `json:"description,omitempty"`
	Impact      string `json:"impact,omitempty"`
	Remediation string `json:"remediation,omitempty"`
	Label       string `json:"label"`
}

// NarrativeResult counts what a gap-fill did.
type NarrativeResult struct {
	// Findings is how many now have AI text in ai/narrative.json.
	Findings int `json:"findings"`
	// Templates is how many templates had a gap, and Cached how many of them
	// were answered without a request.
	Templates int `json:"templates"`
	Cached    int `json:"cached"`
	// Note says why the result is partial.
	Note     string `json:"note,omitempty"`
	Model    string `json:"model"`
	Provider string `json:"provider"`
}

// askNarratives makes one call about a batch of templates and returns the
// stripped text of those the model answered.
func askNarratives(ctx context.Context, env Env, batch []string, infos map[string]templateInfo) (map[string]templateText, error) {
	var b strings.Builder
	b.WriteString("Write the report text for these templates.")
	for _, id := range batch {
		entry := struct {
			Template string        `json:"template"`
			Info     *templateInfo `json:"info,omitempty"`
		}{Template: id}
		if info, ok := infos[id]; ok {
			entry.Info = &info
		}
		j, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		b.WriteString("\n\n" + ai.Untrusted("template", string(j)))
	}
	got := map[string]templateText{}
	_, err := env.call(ctx, ai.Request{
		System:    narrativeSystem,
		Messages:  []ai.Message{{Role: "user", Content: b.String()}},
		Schema:    narrativeSchema,
		MaxTokens: narrativeTokens,
	}, func(raw json.RawMessage) error {
		var doc struct {
			Results []struct {
				Template string `json:"template"`
				templateText
			} `json:"results"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return err
		}
		for _, r := range doc.Results {
			if _, done := got[r.Template]; !done && slices.Contains(batch, r.Template) {
				got[r.Template] = r.templateText.stripped(infos[r.Template].cves(r.Template))
			}
		}
		if len(got) == 0 {
			return errors.New("no result names a listed template")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return got, nil
}

// FillNarratives writes the impact and remediation the report lacks to
// ai/narrative.json, asking the model once per template. Answers are kept in
// <cacheRoot>/ai for later runs. Only the template id and its nuclei info
// block are sent. findings.json is not touched.
//
// When a call fails after others succeeded, those are written with a note.
func FillNarratives(ctx context.Context, env Env, cacheRoot string, found []findings.Finding) (NarrativeResult, error) {
	res := NarrativeResult{Model: env.Model, Provider: env.Provider}
	if err := ai.Authorize(env.RunDir, env.Policy, false); err != nil {
		return res, err
	}
	cache, err := ai.NewSidecar(cacheRoot, templateFeature)
	if err != nil {
		return res, err
	}
	overlay, err := ai.NewSidecar(env.RunDir, overlayFeature)
	if err != nil {
		return res, err
	}

	var gaps []findings.Finding
	for _, f := range found {
		if fingerprintRE.MatchString(f.Fingerprint) && needsNarrative(f.Template) {
			gaps = append(gaps, f)
		}
	}
	// Worst first, so that a budget that runs out has covered those.
	slices.SortStableFunc(gaps, func(a, b findings.Finding) int {
		if d := rankOf(a) - rankOf(b); d != 0 {
			return d
		}
		return strings.Compare(a.Template, b.Template)
	})
	wanted := map[string]bool{}
	var templates []string
	for _, f := range gaps {
		if !wanted[f.Template] {
			wanted[f.Template] = true
			templates = append(templates, f.Template)
		}
	}
	res.Templates = len(templates)
	infos := templateInfos(env.RunDir, wanted)

	key := ai.CacheKey{PromptVersion: narrativePrompt, Model: env.Model, Provider: env.Provider}
	texts := map[string]templateText{}
	var missing []string
	for _, id := range templates {
		raw, ok, err := cache.Get(id, key)
		if err != nil {
			return res, err
		}
		var t templateText
		if ok && json.Unmarshal(raw, &t) == nil {
			texts[id] = t.stripped(infos[id].cves(id))
			res.Cached++
			continue
		}
		missing = append(missing, id)
	}

	var failed error
	for batch := range slices.Chunk(missing, narrativeBatch) {
		got, err := askNarratives(ctx, env, batch, infos)
		if err != nil {
			failed = err
			// A badly formed answer only loses its own batch.
			if errors.Is(err, ErrBadAnswer) && ctx.Err() == nil {
				continue
			}
			break
		}
		entries := map[string]json.RawMessage{}
		for id, t := range got {
			raw, err := json.Marshal(t)
			if err != nil {
				return res, err
			}
			entries[id] = raw
		}
		if err := cache.PutAll(key, entries); err != nil {
			return res, err
		}
		maps.Copy(texts, got)
	}
	switch {
	case failed != nil && (ctx.Err() != nil || len(texts) == 0):
		return res, failed
	case failed != nil:
		res.Note = "Narratives are incomplete: " + failed.Error()
	case len(texts) < len(templates):
		res.Note = fmt.Sprintf("The model did not answer for %d templates.", len(templates)-len(texts))
	}

	entries := map[string]json.RawMessage{}
	for _, f := range gaps {
		t, ok := texts[f.Template]
		if !ok {
			continue
		}
		e := overlayEntry{Impact: strings.TrimSpace(t.Impact), Remediation: strings.TrimSpace(t.Remediation), Label: narrativeLabel}
		// The overlay wins over the template's own description, so one is
		// only offered where info exists and has none.
		if info, ok := infos[f.Template]; ok && info.Description == "" {
			e.Description = strings.TrimSpace(t.Description)
		}
		if e.Description == "" && e.Impact == "" && e.Remediation == "" {
			continue
		}
		raw, err := json.Marshal(e)
		if err != nil {
			return res, err
		}
		entries[f.Fingerprint] = raw
	}
	res.Findings = len(entries)
	return res, overlay.PutAll(key, entries)
}
