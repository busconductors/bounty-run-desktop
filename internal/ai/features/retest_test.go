package features

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/runs"
)

const retestReply = `{"paragraphs":["We retested ex.com.","CVE-2024-1111 is no longer observed, unlike CVE-2019-0001 (CVE-2018-2222).","Next steps."]}`

func retestDiff() runs.DiffResult {
	return runs.DiffResult{
		TargetA: "ex.com", TargetB: "ex.com",
		New: []runs.DiffEntry{{Fingerprint: "aaaaaaaaaaaa", Severity: "high", Template: "cors-misconfiguration:x", Name: "CORS\n# forged",
			Host: "ex.com", URL: "https://u:S3CRET-PASS@ex.com/a?token=S3CRET-QUERY"}},
		Resolved:        []runs.DiffEntry{{Fingerprint: "bbbbbbbbbbbb", Severity: "critical", Template: "CVE-2024-1111", Name: "Old RCE", Host: "ex.com"}},
		Persisting:      []runs.DiffEntry{},
		SeverityChanged: []runs.DiffEntry{{Fingerprint: "cccccccccccc", Severity: "high", Template: "tls:weak", OldSeverity: "low", NewSeverity: "high"}},
	}
}

// retestRuns are two consented runs holding evidence that must never be sent.
func retestRuns(t *testing.T) (older, newer string) {
	t.Helper()
	files := map[string]string{
		"findings.json": `[{"template":"CVE-2024-1111","evidence":"S3CRET-EVIDENCE"}]`,
		"nuclei.jsonl":  `{"template-id":"CVE-2024-1111","response":"S3CRET-RESPONSE"}` + "\n",
	}
	return consentedRun(t, files), consentedRun(t, files)
}

func TestDraftRetestSendsOnlyTheDiff(t *testing.T) {
	f := newFakeVenice(t, retestReply)
	older, newer := retestRuns(t)
	env := f.env(newer)
	env.Policy.SendBodies = true
	res, err := DraftRetest(context.Background(), env, older, retestDiff())
	if err != nil {
		t.Fatal(err)
	}
	prompt := f.prompt(t)
	for _, want := range []string{"ex.com", "cors-misconfiguration:x", "CVE-2024-1111", "https://ex.com/a", "tls:weak", "low", "high"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	for _, banned := range []string{"S3CRET", "aaaaaaaaaaaa", "\n# forged"} {
		if strings.Contains(prompt, banned) {
			t.Errorf("prompt holds %q:\n%s", banned, prompt)
		}
	}
	if len(res.Paragraphs) != 3 || res.Cached {
		t.Fatalf("%+v", res)
	}
	if got := strings.Join(res.Paragraphs, " "); strings.Contains(got, "2019-0001") || strings.Contains(got, "2018-2222") || !strings.Contains(got, "CVE-2024-1111") {
		t.Errorf("invented CVEs: %q", got)
	}
}

func TestDraftRetestExportsMarkdown(t *testing.T) {
	f := newFakeVenice(t, retestReply)
	older, newer := retestRuns(t)
	res, err := DraftRetest(context.Background(), f.env(newer), older, retestDiff())
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(newer, "ai", "retest-"+filepath.Base(older)+".md")
	if res.Path != want {
		t.Fatalf("path = %q, want %q", res.Path, want)
	}
	b, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	md := string(b)
	if md != res.Markdown {
		t.Error("the returned text is not what was written")
	}
	for _, s := range []string{
		"# Retest letter: ex.com", "AI suggestion", "We retested ex.com.",
		"## New (1)", "## Resolved (1)", "## Severity changed (1)", "## Persisting (0)",
		"- low -> high: tls:weak", "- critical: Old RCE",
	} {
		if !strings.Contains(md, s) {
			t.Errorf("letter lacks %q:\n%s", s, md)
		}
	}
	if strings.Contains(md, "S3CRET") || strings.Contains(md, "\n# forged") {
		t.Errorf("letter:\n%s", md)
	}
	if fi, err := os.Stat(res.Path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Error(fi.Mode(), err)
	}
	if _, err := os.Stat(filepath.Join(newer, "ai", "retest.json")); err != nil {
		t.Fatal(err)
	}
	// The same diff, prompt and model is answered from the sidecar.
	env := f.env(newer)
	env.Client = func() (ai.Provider, error) { t.Fatal("a cached letter made a request"); return nil, nil }
	again, err := DraftRetest(context.Background(), env, older, retestDiff())
	if err != nil || !again.Cached || again.Markdown != res.Markdown {
		t.Fatalf("%+v %v", again, err)
	}
}

func TestDraftRetestNeedsConsentOnBothRuns(t *testing.T) {
	f := newFakeVenice(t, retestReply)
	for _, which := range []int{0, 1} {
		older, newer := retestRuns(t)
		if err := ai.WriteConsent([]string{older, newer}[which], false); err != nil {
			t.Fatal(err)
		}
		_, err := DraftRetest(context.Background(), f.env(newer), older, retestDiff())
		if !errors.Is(err, ai.ErrNoConsent) || f.calls() != 0 {
			t.Fatalf("run %d without consent: %v", which, err)
		}
	}
}

func TestDraftRetestRefusals(t *testing.T) {
	f := newFakeVenice(t, `{"paragraphs":[]}`)
	older, newer := retestRuns(t)
	if _, err := DraftRetest(context.Background(), f.env(newer), older, retestDiff()); !errors.Is(err, ErrBadAnswer) {
		t.Fatalf("bad answer: %v", err)
	}
	empty := runs.DiffResult{TargetA: "ex.com", TargetB: "ex.com"}
	if _, err := DraftRetest(context.Background(), f.env(newer), older, empty); err == nil || f.calls() != 1 {
		t.Fatalf("an empty diff was drafted: %v", err)
	}
}
