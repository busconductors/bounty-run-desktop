package features

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/findings"
	"github.com/busconductors/bounty-run-desktop/internal/tracker"
)

const (
	triageFeature = "triage"
	triagePrompt  = "triage-v1"
	// defaultTopN is how many units the prose model looks at again.
	defaultTopN = 15
	// triageChunk is how many findings share a first-pass call when only
	// metadata is sent. With evidence each goes alone, so that what one target
	// response says cannot colour the rating of another finding. An assessment
	// runs to about 500 tokens: more per call would be cut off at chunkTokens,
	// leaving invalid JSON.
	triageChunk  = 5
	chunkTokens  = 4096
	singleTokens = 2048
	maxHistory   = 10
	maxListed    = 40
)

// suggestible are the statuses a triage may suggest; later ones record events
// only the user knows of.
var suggestible = []string{"new", "triaged", "duplicate", "na"}

const triageSystem = "You triage unverified security scanner candidates for a bug-bounty researcher. For every " +
	"candidate listed as `fingerprint | severity | template | name | host | url`, answer once with that fingerprint: " +
	"priority 0-100 (how worth the researcher's time it is to verify and report), bounty_class (the weakness class " +
	"in a few words), rationale, next_steps (2 to 4 safe, concrete verification steps) and suggested_status (new, " +
	"triaged, duplicate or na). Earlier duplicate or not-applicable results for the same template lower the " +
	"priority. Use only the data given. " + ai.UntrustedNotice

const triageScoring = " Evidence is included: also give likely_true_positive from 0 to 1, judged on what the " +
	"response shows, and fp_reason when it looks like a false positive (else an empty string)."

// TriageEntry is the assessment of one finding.
type TriageEntry struct {
	Priority    int      `json:"priority"`
	BountyClass string   `json:"bountyClass"`
	Rationale   string   `json:"rationale"`
	NextSteps   []string `json:"nextSteps"`
	// LikelyTruePositive is nil unless evidence was sent.
	LikelyTruePositive *float64 `json:"likelyTruePositive,omitempty"`
	FPReason           string   `json:"fpReason,omitempty"`
	SuggestedStatus    string   `json:"suggestedStatus"`
	Pass               int      `json:"pass"`
}

// TriageResult is the assessment of a run's findings, by fingerprint.
type TriageResult struct {
	Entries  map[string]TriageEntry `json:"entries"`
	FPScored bool                   `json:"fpScored"`
	// Skipped counts findings without a fingerprint, which are not assessed.
	Skipped int `json:"skipped"`
	// Note says why the result is partial.
	Note     string `json:"note,omitempty"`
	Provider string `json:"provider"`
}

// unit is what one assessment covers: a finding, or a cluster of findings
// assessed through its most severe member.
type unit struct {
	rep     findings.Finding
	fps     []string
	cluster *scanCluster
}

func rankOf(f findings.Finding) int { return severityRank(strings.ToLower(f.Severity)) }

func units(found []findings.Finding, clusters []scanCluster) (out []unit, skipped int) {
	byFP := map[string]findings.Finding{}
	var order []findings.Finding
	for _, f := range found {
		if !fingerprintRE.MatchString(f.Fingerprint) {
			skipped++
			continue
		}
		if _, seen := byFP[f.Fingerprint]; !seen {
			byFP[f.Fingerprint] = f
			order = append(order, f)
		}
	}
	slices.SortStableFunc(order, func(a, b findings.Finding) int { return rankOf(a) - rankOf(b) })
	taken := map[string]bool{}
	for i := range clusters {
		c := &clusters[i]
		var u unit
		for _, f := range order {
			if !taken[f.Fingerprint] && slices.Contains(c.FPs, f.Fingerprint) {
				if len(u.fps) == 0 {
					u = unit{rep: f, cluster: c}
				}
				u.fps = append(u.fps, f.Fingerprint)
				taken[f.Fingerprint] = true
			}
		}
		if len(u.fps) > 0 {
			out = append(out, u)
		}
	}
	for _, f := range order {
		if !taken[f.Fingerprint] {
			out = append(out, unit{rep: f, fps: []string{f.Fingerprint}})
		}
	}
	slices.SortStableFunc(out, func(a, b unit) int { return rankOf(a.rep) - rankOf(b.rep) })
	return out, skipped
}

func triageSchema(scoring bool) json.RawMessage {
	str := `{"type":"string"}`
	props := `"fp":` + str + `,"priority":{"type":"integer","minimum":0,"maximum":100},` +
		`"bounty_class":` + str + `,"rationale":` + str + `,` +
		`"next_steps":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":4},` +
		`"suggested_status":{"type":"string","enum":["new","triaged","duplicate","na"]}`
	required := `"fp","priority","bounty_class","rationale","next_steps","suggested_status"`
	if scoring {
		props += `,"likely_true_positive":{"type":"number","minimum":0,"maximum":1},"fp_reason":` + str
		required += `,"likely_true_positive","fp_reason"`
	}
	return json.RawMessage(`{"type":"object","properties":{"results":{"type":"array","items":{"type":"object",` +
		`"properties":{` + props + `},"required":[` + required + `],"additionalProperties":false}}},` +
		`"required":["results"],"additionalProperties":false}`)
}

// decodeTriage keeps the valid answers about the asked fingerprints; an answer
// about anything else is ignored.
func decodeTriage(raw json.RawMessage, asked map[string]bool, scoring bool) (map[string]TriageEntry, error) {
	var doc struct {
		Results []struct {
			FP       string   `json:"fp"`
			Priority float64  `json:"priority"`
			Class    string   `json:"bounty_class"`
			Why      string   `json:"rationale"`
			Steps    []string `json:"next_steps"`
			Score    *float64 `json:"likely_true_positive"`
			Reason   string   `json:"fp_reason"`
			Status   string   `json:"suggested_status"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	out := map[string]TriageEntry{}
	problem := errors.New("no result names a listed finding")
	for _, r := range doc.Results {
		if _, done := out[r.FP]; !asked[r.FP] || done {
			continue
		}
		e := TriageEntry{
			Priority: int(math.Round(r.Priority)), BountyClass: r.Class, Rationale: r.Why,
			NextSteps: r.Steps, SuggestedStatus: r.Status,
		}
		switch {
		case r.Priority < 0 || r.Priority > 100:
			problem = errors.New("priority is outside 0 to 100")
			continue
		case strings.TrimSpace(r.Class) == "" || strings.TrimSpace(r.Why) == "":
			problem = errors.New("bounty_class or rationale is blank")
			continue
		case !slices.Contains(suggestible, r.Status):
			problem = errors.New("suggested_status is not one of the choices")
			continue
		}
		if err := filled("next_steps", r.Steps, 2, 4); err != nil {
			problem = err
			continue
		}
		if scoring {
			if r.Score == nil || *r.Score < 0 || *r.Score > 1 {
				problem = errors.New("likely_true_positive is outside 0 to 1")
				continue
			}
			e.LikelyTruePositive, e.FPReason = r.Score, r.Reason
		}
		out[r.FP] = e
	}
	if len(out) == 0 {
		return nil, problem
	}
	return out, nil
}

type triage struct {
	runDir  string
	scoring bool
	history []tracker.Finding
	sidecar *ai.Sidecar
	key     ai.CacheKey
	entries map[string]TriageEntry
}

// listing is the untrusted description of the units of one call.
func (t *triage) listing(list []unit, pass int) string {
	var b strings.Builder
	rows := make([]string, len(list))
	for i, u := range list {
		f := u.rep
		url := bareURL(f.URL)
		if t.scoring {
			url = f.URL
		}
		rows[i] = row(f.Fingerprint, f.Severity, f.Template, f.Name, f.Host, url)
	}
	b.WriteString("Candidates:\n" + ai.Untrusted("candidates", listed(rows)))
	var past []string
	for _, h := range t.history {
		same := slices.ContainsFunc(list, func(u unit) bool { return u.rep.Template == h.Template })
		if same && (h.Status == "duplicate" || h.Status == "na") && len(past) < maxHistory {
			past = append(past, row(h.Status, h.Template, h.Title, bareURL(h.URL), h.Notes))
		}
	}
	if len(past) > 0 {
		b.WriteString("\n\nEarlier results for this target (status | template | title | url | notes):\n" +
			ai.Untrusted("history", listed(past)))
	}
	if len(list) > 1 {
		return b.String()
	}
	u := list[0]
	if c := u.cluster; c != nil {
		hosts := c.Hosts[:min(len(c.Hosts), maxListed)]
		b.WriteString(fmt.Sprintf("\n\nThis one stands for %d findings sharing a root cause. Rate them as a whole.\n", len(u.fps)) +
			ai.Untrusted("cluster", row(c.Title)+"\nhosts: "+clip(oneLine(strings.Join(hosts, " ")), listCap/2)))
	}
	if !t.scoring {
		return b.String()
	}
	ex := readExchange(t.runDir, u.rep.Fingerprint)
	// The first pass sees an excerpt: it runs over every finding.
	if pass < 2 {
		ex.request, ex.response, ex.repro = clip(ex.request, 1000), clip(ex.response, 2000), ""
	}
	for _, s := range [][3]string{
		{"Matched evidence", "evidence", clip(evidenceString(t.runDir, u.rep), maxRepro)},
		{"Reproduction command", "repro", ex.repro},
		{"Request", "request.http", ex.request},
		{"Response", "response.http", ex.response},
	} {
		if strings.TrimSpace(s[2]) != "" {
			b.WriteString("\n\n" + s[0] + ":\n" + ai.Untrusted(s[1], s[2]))
		}
	}
	return b.String()
}

// scorable reports whether a call about list carries something to judge a false
// positive on: evidence sent for a single finding that has some stored.
func (t *triage) scorable(list []unit) bool {
	if !t.scoring || len(list) != 1 {
		return false
	}
	f := list[0].rep
	ex := readExchange(t.runDir, f.Fingerprint)
	return ex.request != "" || ex.response != "" || strings.TrimSpace(evidenceString(t.runDir, f)) != ""
}

// ask makes one call about list and stores what it answers for every member.
func (t *triage) ask(ctx context.Context, env Env, list []unit, pass int) error {
	system, tokens, scoring := triageSystem, singleTokens, t.scorable(list)
	if scoring {
		system += triageScoring
	}
	if len(list) > 1 {
		tokens = chunkTokens
	}
	asked := map[string]bool{}
	for _, u := range list {
		asked[u.rep.Fingerprint] = true
	}
	var got map[string]TriageEntry
	if _, err := env.call(ctx, ai.Request{
		System:    system,
		Messages:  []ai.Message{{Role: "user", Content: t.listing(list, pass)}},
		Schema:    triageSchema(scoring),
		MaxTokens: tokens,
	}, func(raw json.RawMessage) (err error) {
		got, err = decodeTriage(raw, asked, scoring)
		return err
	}); err != nil {
		return err
	}
	for _, u := range list {
		e, ok := got[u.rep.Fingerprint]
		if !ok {
			continue
		}
		e.Pass = pass
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}
		for _, fp := range u.fps {
			if err := t.sidecar.Put(fp, t.key, raw); err != nil {
				return err
			}
			t.entries[fp] = e
		}
	}
	return nil
}

// done reports whether every member of u has an assessment from pass or later.
func (t *triage) done(u unit, pass int) bool {
	return !slices.ContainsFunc(u.fps, func(fp string) bool { return t.entries[fp].Pass < pass })
}

// firstPass groups what still needs the fast model into calls.
func (t *triage) firstPass(list []unit) (calls [][]unit) {
	var chunk []unit
	for _, u := range list {
		switch {
		case t.done(u, 1):
		case u.cluster != nil || t.scoring:
			calls = append(calls, []unit{u})
		default:
			chunk = append(chunk, u)
		}
		if len(chunk) == triageChunk {
			calls, chunk = append(calls, chunk), nil
		}
	}
	if len(chunk) > 0 {
		calls = append(calls, chunk)
	}
	// list is ordered by severity: keep that order across calls, so that a
	// budget that runs out has covered the worst first.
	slices.SortStableFunc(calls, func(a, b []unit) int { return rankOf(a[0].rep) - rankOf(b[0].rep) })
	return calls
}

// Triage assesses found in two passes: the fast model over everything, one
// call per cluster, then the prose model over the topN of highest priority
// (0 selects the default). Evidence is sent, and false-positive scores given,
// only when settings, consent and the run's redaction all allow it. It writes
// ai/triage.json and nothing else: no finding is changed or hidden.
//
// When a call fails after others succeeded, those are returned with a note.
func Triage(ctx context.Context, fast, prose Env, found []findings.Finding, history []tracker.Finding, topN int) (TriageResult, error) {
	res := TriageResult{Entries: map[string]TriageEntry{}, Provider: fast.Provider}
	if err := ai.Authorize(fast.RunDir, fast.Policy, false); err != nil {
		return res, err
	}
	if topN <= 0 {
		topN = defaultTopN
	}
	sidecar, err := ai.NewSidecar(fast.RunDir, triageFeature)
	if err != nil {
		return res, err
	}
	t := &triage{
		runDir: fast.RunDir, scoring: ai.Authorize(fast.RunDir, fast.Policy, true) == nil,
		history: history, sidecar: sidecar, entries: res.Entries,
		key: ai.CacheKey{PromptVersion: triagePrompt, Model: fast.Model + "+" + prose.Model, Provider: fast.Provider},
	}
	if t.scoring {
		t.key.PromptVersion += "-evidence"
	}
	res.FPScored = t.scoring
	list, skipped := units(found, readClusters(fast.RunDir))
	res.Skipped = skipped
	for _, u := range list {
		for _, fp := range u.fps {
			raw, ok, err := sidecar.Get(fp, t.key)
			if err != nil {
				return res, err
			}
			var e TriageEntry
			if ok && json.Unmarshal(raw, &e) == nil {
				t.entries[fp] = e
			}
		}
	}

	var failed error
	// run makes one call; false stops the triage. A badly formed answer only
	// loses its own call.
	run := func(env Env, calls []unit, pass int) bool {
		err := t.ask(ctx, env, calls, pass)
		if err == nil {
			return true
		}
		failed = err
		return errors.Is(err, ErrBadAnswer) && ctx.Err() == nil
	}
	ok := true
	for _, call := range t.firstPass(list) {
		if ok = run(fast, call, 1); !ok {
			break
		}
	}
	if ok {
		// Units the prose model already saw count towards topN, whatever their
		// priority is now: a rerun must not pay for the next one in line.
		best, seen := []unit{}, 0
		for _, u := range list {
			switch {
			case t.done(u, 2):
				seen++
			case t.done(u, 1):
				best = append(best, u)
			}
		}
		slices.SortStableFunc(best, func(a, b unit) int {
			return t.entries[b.rep.Fingerprint].Priority - t.entries[a.rep.Fingerprint].Priority
		})
		for _, u := range best[:min(len(best), max(0, topN-seen))] {
			if !run(prose, []unit{u}, 2) {
				break
			}
		}
	}
	switch {
	case failed == nil:
	case ctx.Err() != nil || len(res.Entries) == 0:
		return res, failed
	default:
		res.Note = "Triage is incomplete: " + failed.Error()
	}
	return res, nil
}

// TriageNote is the tracker note that records the stored assessment of fp.
func TriageNote(runDir, fp string) (string, error) {
	if !fingerprintRE.MatchString(fp) {
		return "", errors.New("not a finding fingerprint")
	}
	sidecar, err := ai.NewSidecar(runDir, triageFeature)
	if err != nil {
		return "", err
	}
	raw, ok, err := sidecar.Latest(fp)
	if err != nil {
		return "", err
	}
	var e TriageEntry
	if !ok || json.Unmarshal(raw, &e) != nil {
		return "", errors.New("this finding has not been triaged")
	}
	note := fmt.Sprintf("AI suggestion (triage): priority %d/100, %s. %s Next: %s.",
		e.Priority, oneLine(e.BountyClass), oneLine(e.Rationale), strings.TrimSuffix(oneLine(strings.Join(e.NextSteps, "; ")), "."))
	if e.LikelyTruePositive != nil {
		note += fmt.Sprintf(" Likely true positive: %.0f%%", *e.LikelyTruePositive*100)
		if r := oneLine(e.FPReason); r != "" {
			note += " (" + r + ")"
		}
		note += "."
	}
	return note, nil
}
