package features

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/reports"
)

// TestSummaryShowsInEngineReport drives the vendored engine: the sidecar must
// be the shape its report overlay reads, and deleting it must undo it.
func TestSummaryShowsInEngineReport(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil || exec.Command(py, "-c", "import requests").Run() != nil {
		t.Skip("python3 with requests not available")
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "..", "third_party", "bounty-run", "bounty_run.py"))
	if err != nil {
		t.Fatal(err)
	}
	engine := func(args ...string) ([]byte, error) {
		cmd := exec.Command(py, append([]string{"-B", script}, args...)...)
		return cmd.Output()
	}
	dir := consentedRun(t, map[string]string{"run_state.json": `{"v":1,"target":"ex.com","subs":["ex.com"],
"rows":[],"cf":{"target":"ex.com","cloudflare":false,"evidence":[]},"origins":[],
"findings":[{"severity":"high","template":"rce","name":"Remote code execution","host":"ex.com","url":"https://ex.com/run"}],
"content":[],"provenance":{},"skip":[],"duration_s":1.5,"run_time":"2026-01-02 03:04:05"}`})
	regen := func() (html, findings string) {
		t.Helper()
		if _, err := reports.Regenerate(engine, dir); err != nil {
			t.Fatal(err)
		}
		read := func(name string) string {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		return read("summary.html"), read("findings.json")
	}
	original, findings := regen()

	f := newFakeVenice(t, `{"paragraphs":["Drafted paragraph one.","Two <script>.","Three."],"top_risks":["a","b","c"],"tone":"client-pentest"}`)
	if _, err := DraftSummary(context.Background(), f.env(dir), ToneClient); err != nil {
		t.Fatal(err)
	}
	drafted, findingsAfter := regen()
	for _, want := range []string{"AI suggestion", "Drafted paragraph one.", "Two &lt;script&gt;."} {
		if !strings.Contains(drafted, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if findingsAfter != findings {
		t.Error("findings.json changed")
	}
	if err := os.Remove(filepath.Join(dir, "ai", "summary.json")); err != nil {
		t.Fatal(err)
	}
	if restored, _ := regen(); restored != original {
		t.Error("report without the sidecar differs from the original")
	}
}
