package features

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/findings"
	"github.com/busconductors/bounty-run-desktop/internal/tracker"
)

const (
	submissionFeature = "submission"
	submissionPrompt  = "submission-v1"
	submissionTokens  = 4096
)

var fingerprintRE = regexp.MustCompile(`^[0-9a-f]{12}$`)

var submissionSchema = json.RawMessage(`{"type":"object","properties":{` +
	`"title":{"type":"string"},"summary":{"type":"string"},"cvss_vector":{"type":"string"},` +
	`"severity_rationale":{"type":"string"},` +
	`"steps":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":20},` +
	`"impact":{"type":"string"},"remediation":{"type":"string"},` +
	`"references":{"type":"array","items":{"type":"string"},"maxItems":20}},` +
	`"required":["title","summary","cvss_vector","severity_rationale","steps","impact","remediation","references"],` +
	`"additionalProperties":false}`)

const submissionSystem = "You draft a bug-bounty submission for one scanner candidate, for the researcher to " +
	"verify and edit before sending. Use only the data given. Never claim exploitation, access, data or impact " +
	"that it does not show; where proof is missing, write the step that would obtain it as something still to " +
	"verify. cvss_vector is a CVSS 3.1 vector such as CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:L/I:N/A:N, rated on " +
	"what is shown. Name a CVE id only if the data names it. Plain text without markdown. " + ai.UntrustedNotice

// Submission is the model's draft.
type Submission struct {
	Title             string   `json:"title"`
	Summary           string   `json:"summary"`
	CVSSVector        string   `json:"cvss_vector"`
	SeverityRationale string   `json:"severity_rationale"`
	Steps             []string `json:"steps"`
	Impact            string   `json:"impact"`
	Remediation       string   `json:"remediation"`
	References        []string `json:"references"`
}

// storedSubmission is a draft as the sidecar keeps it.
type storedSubmission struct {
	Submission
	Severity   string `json:"severity"`
	Template   string `json:"template"`
	Affected   string `json:"affected"`
	BodiesSent bool   `json:"bodies_sent"`
}

// SubmissionResult is a draft and where it came from.
type SubmissionResult struct {
	Submission
	Fingerprint string `json:"fingerprint"`
	BodiesSent  bool   `json:"bodiesSent"`
	Cached      bool   `json:"cached"`
	Model       string `json:"model"`
	Provider    string `json:"provider"`
}

// SubmissionModel picks the critical model for a critical or high finding when
// the user asked for it, else the prose model.
func SubmissionModel(severity, prose, critical string, useCritical bool) string {
	if useCritical && critical != "" && severityRank(strings.ToLower(severity)) <= severityRank("high") {
		return critical
	}
	return prose
}

// cvssBase and cvssExtra are the CVSS 3.1 metrics and their values.
var (
	cvssBase = map[string]string{
		"AV": "NALP", "AC": "LH", "PR": "NLH", "UI": "NR", "S": "UC", "C": "HLN", "I": "HLN", "A": "HLN",
	}
	cvssExtra = map[string]string{
		"E": "XUPFH", "RL": "XOTWU", "RC": "XURC", "CR": "XLMH", "IR": "XLMH", "AR": "XLMH",
		"MAV": "XNALP", "MAC": "XLH", "MPR": "XNLH", "MUI": "XNR", "MS": "XUC",
		"MC": "XNLH", "MI": "XNLH", "MA": "XNLH",
	}
)

// validCVSS checks s against the CVSS 3.1 vector grammar: the prefix, every
// base metric once, and no unknown or repeated metric.
func validCVSS(s string) bool {
	parts := strings.Split(s, "/")
	if len(parts) < 1+len(cvssBase) || parts[0] != "CVSS:3.1" {
		return false
	}
	seen := map[string]bool{}
	base := 0
	for _, p := range parts[1:] {
		name, value, ok := strings.Cut(p, ":")
		allowed, isBase := cvssBase[name]
		if !isBase {
			allowed = cvssExtra[name]
		}
		if !ok || seen[name] || len(value) != 1 || !strings.Contains(allowed, value) {
			return false
		}
		seen[name] = true
		if isBase {
			base++
		}
	}
	return base == len(cvssBase)
}

// decodeSubmission checks a draft and removes every CVE id the scanner did not
// name for this finding.
func decodeSubmission(raw json.RawMessage, s *Submission, cves cveSet) error {
	*s = Submission{}
	if err := json.Unmarshal(raw, s); err != nil {
		return err
	}
	s.CVSSVector = strings.TrimSpace(s.CVSSVector)
	if !validCVSS(s.CVSSVector) {
		return errors.New("cvss_vector is not a CVSS 3.1 vector")
	}
	for _, p := range []*string{&s.Title, &s.Summary, &s.SeverityRationale, &s.Impact, &s.Remediation} {
		*p = cves.strip(*p)
	}
	for i := range s.Steps {
		s.Steps[i] = cves.strip(s.Steps[i])
	}
	// A reference that names an invented CVE is dropped whole, not left broken.
	s.References = slices.DeleteFunc(s.References, func(r string) bool {
		return strings.TrimSpace(r) == "" || cves.invented(r)
	})
	for name, v := range map[string]string{
		"title": s.Title, "summary": s.Summary, "severity_rationale": s.SeverityRationale,
		"impact": s.Impact, "remediation": s.Remediation,
	} {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s is blank", name)
		}
	}
	return filled("steps", s.Steps, 1, 20)
}

// submissionInput is the user message. Without bodies it carries the finding's
// metadata only: no query, header, evidence string or exchange.
func submissionInput(f findings.Finding, n narrative, ex exchange, rows []tracker.Finding, evidence string, bodies bool) (string, error) {
	var b strings.Builder
	section := func(title, label, text string) {
		if strings.TrimSpace(text) != "" {
			b.WriteString("\n\n" + title + ":\n" + ai.Untrusted(label, text))
		}
	}
	b.WriteString("Draft the submission for this candidate.")
	url := bareURL(f.URL)
	if bodies {
		url = f.URL
	}
	section("Finding (severity | template | name | host | url)", "finding", row(f.Severity, f.Template, f.Name, f.Host, url))
	if !bodies {
		n.CVSSVector = bareURL(n.CVSSVector)
	}
	meta, err := json.MarshalIndent(n, "", " ")
	if err != nil {
		return "", err
	}
	if string(meta) != "{}" {
		section("What the scanner's template says", "narrative", string(meta))
	}
	for _, r := range rows {
		if r.Fingerprint == f.Fingerprint {
			lines := []string{"status: " + r.Status, fmt.Sprintf("seen %d times since %s", r.SeenCount, r.FirstSeen)}
			if r.Program != "" {
				lines = append(lines, "program: "+oneLine(r.Program))
			}
			section("Tracker record", "tracker", strings.Join(lines, "\n"))
			break
		}
	}
	if !bodies {
		section("Reproduction (request details withheld)", "repro", bareRepro(ex.repro))
		return b.String(), nil
	}
	section("Matched evidence", "evidence", clip(evidence, maxRepro))
	section("Reproduction command", "repro", ex.repro)
	section("Request", "request.http", ex.request)
	section("Response", "response.http", ex.response)
	return b.String(), nil
}

// evidenceString is the short match the engine put on the finding itself.
func evidenceString(runDir string, f findings.Finding) string {
	st, err := os.ReadFile(filepath.Join(runDir, "findings.json"))
	if err != nil {
		return ""
	}
	var all []struct {
		Template, Host, URL, Evidence string
	}
	if json.Unmarshal(st, &all) != nil {
		return ""
	}
	for _, x := range all {
		if x.Template == f.Template && x.Host == f.Host && x.URL == f.URL {
			return x.Evidence
		}
	}
	return ""
}

// DraftSubmission drafts the submission of one finding and keeps it in
// ai/submission.json, keyed by fingerprint. Bodies go with it only when
// settings, consent and the run's redaction all allow it. A stored draft from
// the same prompt and model is returned unless redraft is set.
func DraftSubmission(ctx context.Context, env Env, f findings.Finding, rows []tracker.Finding, redraft bool) (SubmissionResult, error) {
	res := SubmissionResult{Fingerprint: f.Fingerprint, Model: env.Model, Provider: env.Provider}
	if !fingerprintRE.MatchString(f.Fingerprint) {
		return res, errors.New("this finding has no fingerprint")
	}
	if err := ai.Authorize(env.RunDir, env.Policy, false); err != nil {
		return res, err
	}
	sidecar, err := ai.NewSidecar(env.RunDir, submissionFeature)
	if err != nil {
		return res, err
	}
	n := readNarrative(env.RunDir, f)
	cves := cveSet{}
	for _, s := range slices.Concat(n.CVE, n.References) {
		cves.add(s)
	}
	key := ai.CacheKey{PromptVersion: submissionPrompt, Model: env.Model, Provider: env.Provider}
	if !redraft {
		raw, ok, err := sidecar.Get(f.Fingerprint, key)
		if err != nil {
			return res, err
		}
		var stored storedSubmission
		if ok && json.Unmarshal(raw, &stored) == nil && validCVSS(stored.CVSSVector) {
			res.Submission, res.BodiesSent, res.Cached = stored.Submission, stored.BodiesSent, true
			return res, nil
		}
	}
	bodies := ai.Authorize(env.RunDir, env.Policy, true) == nil
	input, err := submissionInput(f, n, readExchange(env.RunDir, f.Fingerprint), rows, evidenceString(env.RunDir, f), bodies)
	if err != nil {
		return res, err
	}
	if _, err := env.call(ctx, ai.Request{
		System:    submissionSystem,
		Messages:  []ai.Message{{Role: "user", Content: input}},
		Schema:    submissionSchema,
		MaxTokens: submissionTokens,
	}, func(raw json.RawMessage) error { return decodeSubmission(raw, &res.Submission, cves) }); err != nil {
		return res, err
	}
	res.BodiesSent = bodies
	stored, err := json.Marshal(storedSubmission{
		Submission: res.Submission, Severity: f.Severity, Template: f.Template, Affected: f.URL, BodiesSent: bodies,
	})
	if err != nil {
		return res, err
	}
	return res, sidecar.Put(f.Fingerprint, key, stored)
}

// markdown renders a stored draft. Every value is one line, so that model text
// cannot forge headings.
func markdown(s storedSubmission) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n_AI suggestion: an unverified draft. Check every claim before submitting._\n\n", oneLine(s.Title))
	fmt.Fprintf(&b, "- Affected: %s\n- Severity: %s\n- CVSS: %s\n- Template: %s\n",
		oneLine(s.Affected), oneLine(s.Severity), s.CVSSVector, oneLine(s.Template))
	section := func(title, text string) {
		fmt.Fprintf(&b, "\n## %s\n\n%s\n", title, oneLine(text))
	}
	section("Summary", s.Summary)
	section("Severity rationale", s.SeverityRationale)
	b.WriteString("\n## Steps to reproduce\n\n")
	for i, step := range s.Steps {
		fmt.Fprintf(&b, "%d. %s\n", i+1, oneLine(step))
	}
	section("Impact", s.Impact)
	section("Remediation", s.Remediation)
	if len(s.References) > 0 {
		b.WriteString("\n## References\n\n")
		for _, r := range s.References {
			fmt.Fprintf(&b, "- %s\n", oneLine(r))
		}
	}
	return b.String()
}

// ExportSubmission writes the stored draft of fp as Markdown beside the sidecar
// and returns the file's path.
func ExportSubmission(runDir, fp string) (string, error) {
	if !fingerprintRE.MatchString(fp) {
		return "", errors.New("not a finding fingerprint")
	}
	sidecar, err := ai.NewSidecar(runDir, submissionFeature)
	if err != nil {
		return "", err
	}
	raw, ok, err := sidecar.Latest(fp)
	if err != nil {
		return "", err
	}
	var s storedSubmission
	if !ok || json.Unmarshal(raw, &s) != nil {
		return "", errors.New("there is no draft for this finding yet")
	}
	path := filepath.Join(runDir, "ai", submissionFeature+"-"+fp+".md")
	return path, ai.WritePrivate(path, []byte(markdown(s)))
}
