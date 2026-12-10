package features

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/findings"
)

// The finding of the engine's tests/test_regen.py fixture, so that the golden
// overlay is checked against the same run the engine's reader is tested on.
var regenFinding = findings.Finding{
	Template: "exposed-panel", Host: "a.example.com", URL: "https://a.example.com/admin",
	Severity: "high", Name: "Exposed admin panel", Fingerprint: "e69a6fe92517",
}

const regenNuclei = `{"template-id":"exposed-panel","host":"a.example.com","matched-at":"https://a.example.com/admin",` +
	`"info":{"name":"Exposed admin panel","description":"Admin console reachable without auth",` +
	`"reference":["https://example.com/ref"],"classification":{"cvss-score":7.5,"cwe-id":["CWE-306"]}},` +
	`"request":"GET /admin\r\nCookie: S3CRET-REQUEST","response":"S3CRET-RESPONSE",` +
	`"extracted-results":["S3CRET-EXTRACT"],"curl-command":"curl -H 'X: S3CRET-CURL'"}` + "\n"

const regenReply = `{"results":[{"template":"exposed-panel","description":"MODEL DESCRIPTION",` +
	`"impact":"An <exposed> panel may let an attacker reach administration.",` +
	`"remediation":"Restrict the panel to a trusted network."}]}`

type overlayFile struct {
	V    int `json:"v"`
	ByFP map[string]struct {
		Description string `json:"description"`
		Impact      string `json:"impact"`
		Remediation string `json:"remediation"`
		Label       string `json:"label"`
	} `json:"by_fp"`
}

func readOverlay(t *testing.T, runDir string) overlayFile {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(runDir, "ai", "narrative.json"))
	if err != nil {
		t.Fatal(err)
	}
	var o overlayFile
	if err := json.Unmarshal(b, &o); err != nil {
		t.Fatal(err)
	}
	return o
}

func TestFillNarrativesMatchesGoldenOverlay(t *testing.T) {
	f := newFakeVenice(t, regenReply)
	dir := consentedRun(t, map[string]string{"nuclei.jsonl": regenNuclei})
	res, err := FillNarratives(context.Background(), f.env(dir), t.TempDir(), []findings.Finding{regenFinding})
	if err != nil {
		t.Fatal(err)
	}
	if res.Findings != 1 || res.Templates != 1 || res.Cached != 0 {
		t.Fatalf("%+v", res)
	}
	got, err := os.ReadFile(filepath.Join(dir, "ai", "narrative.json"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "narrative.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Fatalf("overlay differs from the golden file:\n%s\nwant\n%s", gb, wb)
	}
}

// The golden overlay goes through the vendored engine's own report command.
func TestGoldenOverlayIsReadByTheEngine(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	engine, err := filepath.Abs(filepath.Join("..", "..", "..", "third_party", "bounty-run", "bounty_run.py"))
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile(filepath.Join("testdata", "narrative.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	finding := `{"severity":"high","template":"exposed-panel","name":"Exposed admin panel","host":"a.example.com","url":"https://a.example.com/admin"}`
	for name, content := range map[string]string{
		"run_state.json": `{"v":1,"target":"example.com","subs":["a.example.com"],"rows":[],"cf":{"cloudflare":false},` +
			`"origins":[],"findings":[` + finding + `],"content":[],"provenance":{},"skip":[],"duration_s":1}`,
		"nuclei.jsonl":      regenNuclei,
		"ai/narrative.json": string(golden),
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(python, "-B", engine, "report", dir, "--json")
	cmd.Env = append(os.Environ(), "BOUNTY_RUN_DATA="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("engine report: %v\n%s", err, out)
	}
	html, err := os.ReadFile(filepath.Join(dir, "summary.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"An &lt;exposed&gt; panel may let an attacker reach administration.",
		"Restrict the panel to a trusted network.", "AI suggestion",
		"Admin console reachable without auth",
	} {
		if !strings.Contains(string(html), want) {
			t.Errorf("report lacks %q", want)
		}
	}
}

func TestFillNarrativesSendsOnlyInfoAndTemplateID(t *testing.T) {
	f := newFakeVenice(t, regenReply)
	dir := consentedRun(t, map[string]string{"nuclei.jsonl": regenNuclei})
	found := []findings.Finding{
		regenFinding,
		{Template: "metis:web/login", Name: "S3CRET-NAME", Host: "m.example.com", URL: "https://m.example.com/?token=S3CRET-URL", Severity: "low", Fingerprint: "aaaaaaaaaaaa"},
		{Template: "nikto:headers:999", Name: "S3CRET-NIKTO", Host: "n.example.com", Severity: "info", Fingerprint: "bbbbbbbbbbbb"},
		{Template: "cors-misconfiguration:reflect", Host: "c.example.com", Severity: "high", Fingerprint: "cccccccccccc"},
		{Template: "no-fingerprint", Severity: "high"},
	}
	// Even with bodies switched on, none is ever sent.
	env := f.env(dir)
	env.Policy.SendBodies = true
	if _, err := FillNarratives(context.Background(), env, t.TempDir(), found); err != nil {
		t.Fatal(err)
	}
	prompt := f.prompt(t)
	for _, want := range []string{"exposed-panel", "metis:web/login", "nikto:headers:999", "Admin console reachable without auth", "https://example.com/ref"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	for _, banned := range []string{"S3CRET", "a.example.com", "m.example.com", "n.example.com", "cors-misconfiguration", "no-fingerprint"} {
		if strings.Contains(prompt, banned) {
			t.Errorf("prompt holds %q:\n%s", banned, prompt)
		}
	}
}

func TestFillNarrativesCachesPerTemplateAcrossRuns(t *testing.T) {
	f := newFakeVenice(t, regenReply)
	root := t.TempDir()
	first := consentedRun(t, map[string]string{"nuclei.jsonl": regenNuclei})
	if _, err := FillNarratives(context.Background(), f.env(first), root, []findings.Finding{regenFinding}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "ai", "template-narratives.json")); err != nil {
		t.Fatal(err)
	}
	second := consentedRun(t, map[string]string{"nuclei.jsonl": regenNuclei})
	other := regenFinding
	other.Host, other.Fingerprint = "b.example.com", "dddddddddddd"
	env := f.env(second)
	env.Client = func() (ai.Provider, error) { t.Fatal("a cached template made a request"); return nil, nil }
	res, err := FillNarratives(context.Background(), env, root, []findings.Finding{other})
	if err != nil {
		t.Fatal(err)
	}
	if res.Cached != 1 || res.Findings != 1 || f.calls() != 1 {
		t.Fatalf("%+v, %d calls", res, f.calls())
	}
	if got := readOverlay(t, second).ByFP["dddddddddddd"]; got.Impact == "" || got.Label != "AI suggestion" {
		t.Fatalf("%+v", got)
	}
}

func TestFillNarrativesFillsOnlyGapsAndStripsCVEs(t *testing.T) {
	// The template has no description, so the model's is kept.
	nuclei := `{"template-id":"CVE-2024-1111","host":"h","matched-at":"u","info":{"name":"x",` +
		`"classification":{"cve-id":"cve-2024-2222"},"reference":["https://nvd.nist.gov/vuln/detail/CVE-2024-3333"]}}` + "\n"
	reply := `{"results":[{"template":"CVE-2024-1111","description":"Same family as CVE-2019-0001.",` +
		`"impact":"CVE-2024-1111, CVE-2024-2222 and CVE-2024-3333 apply (CVE-2023-9999).","remediation":"CVE-2020-5555"},` +
		`{"template":"unasked","description":"d","impact":"i","remediation":"r"}]}`
	f := newFakeVenice(t, reply)
	dir := consentedRun(t, map[string]string{"nuclei.jsonl": nuclei})
	found := []findings.Finding{{Template: "CVE-2024-1111", Severity: "high", Fingerprint: "aaaaaaaaaaaa"}}
	res, err := FillNarratives(context.Background(), f.env(dir), t.TempDir(), found)
	if err != nil {
		t.Fatal(err)
	}
	got := readOverlay(t, dir)
	e := got.ByFP["aaaaaaaaaaaa"]
	all := e.Description + e.Impact + e.Remediation
	for _, bad := range []string{"2019-0001", "2023-9999", "2020-5555"} {
		if strings.Contains(all, bad) {
			t.Errorf("invented CVE-%s kept: %q", bad, all)
		}
	}
	for _, good := range []string{"CVE-2024-1111", "CVE-2024-2222", "CVE-2024-3333"} {
		if !strings.Contains(e.Impact, good) {
			t.Errorf("%s stripped: %q", good, e.Impact)
		}
	}
	if e.Description == "" || e.Remediation != "" || len(got.ByFP) != 1 || res.Findings != 1 {
		t.Fatalf("%+v %+v", got, res)
	}
}

// An empty answer means the data did not say enough: the report's own text
// stays, and the template is not asked about again.
func TestFillNarrativesKeepsReportTextOnEmptyAnswer(t *testing.T) {
	f := newFakeVenice(t, `{"results":[{"template":"nikto:x:1","description":"d","impact":"","remediation":""}]}`)
	dir := consentedRun(t, nil)
	root := t.TempDir()
	found := []findings.Finding{{Template: "nikto:x:1", Severity: "low", Fingerprint: "aaaaaaaaaaaa"}}
	for range 2 {
		res, err := FillNarratives(context.Background(), f.env(dir), root, found)
		if err != nil || res.Findings != 0 {
			t.Fatalf("%+v %v", res, err)
		}
	}
	if f.calls() != 1 {
		t.Fatalf("%d calls", f.calls())
	}
	if _, err := os.Stat(filepath.Join(dir, "ai", "narrative.json")); !os.IsNotExist(err) {
		t.Fatalf("an empty overlay was written: %v", err)
	}
}

func TestFillNarrativesRefusals(t *testing.T) {
	f := newFakeVenice(t, regenReply)
	found := []findings.Finding{regenFinding}
	_, err := FillNarratives(context.Background(), f.env(t.TempDir()), t.TempDir(), found)
	if !errors.Is(err, ai.ErrNoConsent) || f.calls() != 0 {
		t.Fatalf("consent off: %v", err)
	}
	dir := consentedRun(t, nil)
	f.reply = `{"nope":1}`
	if _, err := FillNarratives(context.Background(), f.env(dir), t.TempDir(), found); !errors.Is(err, ErrBadAnswer) {
		t.Fatalf("bad answer: %v", err)
	}
}

// What one batch paid for is kept when a later one fails.
func TestFillNarrativesKeepsPartialResults(t *testing.T) {
	var found []findings.Finding
	for i := range narrativeBatch + 1 {
		id := "tpl-" + string(rune('a'+i))
		found = append(found, findings.Finding{Template: id, Severity: "low", Fingerprint: strings.Repeat(string("0123456789"[i%10]), 11) + "a"})
	}
	f := newFakeVenice(t, "")
	n := 0
	f.answer = func(string) string {
		n++
		if n > 1 {
			return "not json"
		}
		return `{"results":[{"template":"tpl-a","description":"","impact":"i","remediation":"r"}]}`
	}
	res, err := FillNarratives(context.Background(), f.env(consentedRun(t, nil)), t.TempDir(), found)
	if err != nil {
		t.Fatal(err)
	}
	if res.Findings != 1 || res.Note == "" {
		t.Fatalf("%+v", res)
	}
}

// The eligibility list mirrors the engine's category registry; this fails when
// a synced engine adds or renames a category.
func TestNarrativeCategoriesMirrorTheEngine(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "third_party", "bounty-run", "runner", "categories.py"))
	if err != nil {
		t.Fatal(err)
	}
	rows := regexp.MustCompile(`Category\("(\w+)", "[^"]*", "([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(rows) < 15 {
		t.Fatalf("found only %d categories", len(rows))
	}
	for _, r := range rows {
		key, template := r[1], r[2]
		if strings.HasSuffix(template, ":") {
			template += "x"
		}
		if got, want := needsNarrative(template), key == "metis" || key == "nikto"; got != want {
			t.Errorf("needsNarrative(%q) = %v, want %v", template, got, want)
		}
	}
	for _, template := range []string{"CVE-2021-44228", "tech-detect", "exposed-panel"} {
		if !needsNarrative(template) {
			t.Errorf("plain nuclei template %q is not eligible", template)
		}
	}
	if needsNarrative("") {
		t.Error("a finding without a template is eligible")
	}
}
