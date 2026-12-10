package features

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
)

const runState = `{"v":1,"target":"ex.com","subs":["ex.com","a.ex.com"],
"rows":[{"host":"ex.com","status":200,"cloudflare":true},{"host":"a.ex.com","status":null}],
"cf":{"target":"ex.com","cloudflare":true,"evidence":["HEADER-EVIDENCE"]},
"origins":[{"ip":"192.0.2.1","tier":"CONFIRMED","reason":"ORIGIN-REASON"}],
"findings":[
 {"severity":"low","template":"cors","name":"CORS reflects origin","host":"a.ex.com","url":"https://a.ex.com/"},
 {"severity":"critical","template":"rce","name":"Remote code execution","host":"ex.com",
  "url":"https://user:pw@ex.com/run?token=QUERY-SECRET#frag","evidence":"EVIDENCE-SECRET",
  "request":"REQUEST-SECRET","response":{"http":"BODY-SECRET"},"curl-command":"CURL-SECRET","extracted-results":["EXTRACT-SECRET"]},
 {"severity":"critical","template":"rce","name":"Remote code execution","host":"ex.com",
  "url":"https://user:pw@ex.com/run?token=QUERY-SECRET#frag"}],
"content":["/CONTENT-PATH"],"provenance":{},"skip":["dork","nikto"],"duration_s":61.5,
"client":"Acme","engagement":"Q4 test","prepared_by":"op","team":null}`

const clusters = `{"v":1,"clusters":[{"id":"x","title":"CORS across assets","template":"cors","severity":"low","hosts":["a","b"],"fps":["1","2"]}]}`

const goodSummary = `{"paragraphs":["One.","Two.","Three."],"top_risks":["R1","R2","R3"],"tone":"client-pentest"}`

func summaryRun(t *testing.T) string {
	return consentedRun(t, map[string]string{"run_state.json": runState, "clusters.json": clusters})
}

func TestSummaryPromptCarriesMetadataOnly(t *testing.T) {
	f := newFakeVenice(t, goodSummary)
	if _, err := DraftSummary(context.Background(), f.env(summaryRun(t)), ToneClient); err != nil {
		t.Fatal(err)
	}
	p := f.prompt(t)
	for _, secret := range []string{"BODY-SECRET", "response.http", "REQUEST-SECRET", "EVIDENCE-SECRET", "CURL-SECRET",
		"EXTRACT-SECRET", "QUERY-SECRET", "user:pw", "HEADER-EVIDENCE", "ORIGIN-REASON", "CONTENT-PATH"} {
		if strings.Contains(p, secret) {
			t.Errorf("prompt contains %q", secret)
		}
	}
	for _, want := range []string{
		"critical | rce | Remote code execution | ex.com | https://ex.com/run\n", "CORS across assets",
		`"subdomains": 2`, `"live_hosts": 1`, `"CONFIRMED": 1`, `"dork"`, "Acme", "Q4 test",
		`"critical": 1`, "<untrusted", "client penetration test",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q:\n%s", want, p)
		}
	}
	if strings.Index(p, "critical | rce") > strings.Index(p, "low | cors") {
		t.Error("candidates are not ordered by severity")
	}
	body := f.bodies[0]
	for _, want := range []string{`"minItems":3`, `"maxItems":6`, `"top_risks"`, `"model":"deepseek-v4-1-flash-1017"`} {
		if !strings.Contains(body, want) {
			t.Errorf("request lacks %s", want)
		}
	}
}

func TestSummaryWritesOverlayAndCaches(t *testing.T) {
	f := newFakeVenice(t, goodSummary)
	dir := summaryRun(t)
	res, err := DraftSummary(context.Background(), f.env(dir), ToneClient)
	if err != nil || res.Cached || len(res.Paragraphs) != 3 || len(res.TopRisks) != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	overlay := func() (doc struct {
		V          int
		Model      string
		Paragraphs []string
		Tone       string
	}) {
		b, err := os.ReadFile(filepath.Join(dir, "ai", "summary.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	if d := overlay(); d.V != 1 || d.Model != ai.DefaultModel || len(d.Paragraphs) != 3 || d.Tone != ToneClient {
		t.Fatalf("overlay = %+v", d)
	}
	again, err := DraftSummary(context.Background(), f.env(dir), ToneClient)
	if err != nil || !again.Cached || f.calls() != 1 {
		t.Fatalf("cache: %+v %v calls=%d", again, err, f.calls())
	}
	// The other tone is its own draft, and going back republishes the first.
	f.reply = `{"paragraphs":["B1.","B2.","B3."],"top_risks":["a","b","c"],"tone":"bounty-triage"}`
	if _, err := DraftSummary(context.Background(), f.env(dir), ToneBounty); err != nil || f.calls() != 2 {
		t.Fatal(err, f.calls())
	}
	if d := overlay(); d.Paragraphs[0] != "B1." {
		t.Fatalf("overlay = %+v", d)
	}
	if _, err := DraftSummary(context.Background(), f.env(dir), ToneClient); err != nil || f.calls() != 2 {
		t.Fatal(err, f.calls())
	}
	if d := overlay(); d.Paragraphs[0] != "One." {
		t.Fatalf("overlay = %+v", d)
	}
}

func TestSummaryRefusals(t *testing.T) {
	f := newFakeVenice(t, goodSummary)
	ctx := context.Background()
	dir := summaryRun(t)

	if err := ai.WriteConsent(dir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := DraftSummary(ctx, f.env(dir), ToneClient); !errors.Is(err, ai.ErrNoConsent) {
		t.Errorf("consent off: %v", err)
	}
	if err := ai.WriteConsent(dir, true); err != nil {
		t.Fatal(err)
	}
	env := f.env(dir)
	env.Policy.Enabled = false
	if _, err := DraftSummary(ctx, env, ToneClient); !errors.Is(err, ai.ErrDisabled) {
		t.Errorf("disabled: %v", err)
	}
	if _, err := DraftSummary(ctx, f.env(dir), "sales"); err == nil {
		t.Error("unknown tone accepted")
	}
	env = f.env(dir)
	env.CapTokens = 100
	if _, err := DraftSummary(ctx, env, ToneClient); !errors.Is(err, ai.ErrBudgetExceeded) {
		t.Errorf("budget: %v", err)
	}
	if _, err := DraftSummary(ctx, f.env(consentedRun(t, nil)), ToneClient); err == nil || !strings.Contains(err.Error(), "run_state.json") {
		t.Errorf("no state: %v", err)
	}
	if f.calls() != 0 {
		t.Errorf("%d calls were made", f.calls())
	}
}

func TestSummaryRejectsOffSchemaAnswers(t *testing.T) {
	for name, reply := range map[string]string{
		"two paragraphs":   `{"paragraphs":["a","b"],"top_risks":["1","2","3"],"tone":"client-pentest"}`,
		"seven paragraphs": `{"paragraphs":["1","2","3","4","5","6","7"],"top_risks":["1","2","3"],"tone":"client-pentest"}`,
		"blank paragraph":  `{"paragraphs":["a"," ","c"],"top_risks":["1","2","3"],"tone":"client-pentest"}`,
		"two risks":        `{"paragraphs":["a","b","c"],"top_risks":["1","2"],"tone":"client-pentest"}`,
		"wrong type":       `{"paragraphs":"a","top_risks":[],"tone":"client-pentest"}`,
	} {
		f := newFakeVenice(t, reply)
		dir := summaryRun(t)
		_, err := DraftSummary(context.Background(), f.env(dir), ToneClient)
		if !errors.Is(err, ErrBadAnswer) {
			t.Errorf("%s: err = %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "ai", "summary.json")); !os.IsNotExist(err) {
			t.Errorf("%s: a sidecar was written", name)
		}
	}
}

func TestSummaryProviderErrorHidesKey(t *testing.T) {
	f := newFakeVenice(t, "bad key test-key")
	f.status = http.StatusUnauthorized
	_, err := DraftSummary(context.Background(), f.env(summaryRun(t)), ToneClient)
	if err == nil || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("err = %v", err)
	}
}

func TestSummaryManyCandidatesStayWhole(t *testing.T) {
	var findings []string
	for i := range 600 {
		findings = append(findings, `{"severity":"info","template":"t`+strings.Repeat("x", 40)+`","name":"n","host":"h`+
			strings.Repeat("0", i%7)+`","url":"https://ex.com/`+strings.Repeat("p", i%500)+`"}`)
	}
	state := `{"v":1,"target":"ex.com","findings":[` + strings.Join(findings, ",") + `]}`
	f := newFakeVenice(t, goodSummary)
	if _, err := DraftSummary(context.Background(), f.env(consentedRun(t, map[string]string{"run_state.json": state})), ToneClient); err != nil {
		t.Fatal(err)
	}
	p := f.prompt(t)
	if strings.Contains(p, "[truncated") || !strings.Contains(p, "more not listed") {
		t.Error("the list must be cut at a line, with the omitted count")
	}
}
