package features

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/doctor"
)

const goodExplanation = `{"cause":"nuclei is not installed","evidence_lines":["nuclei not found"],"fix_steps":["Install nuclei from Doctor"],"settings_hint":"paths.toolDirs"}`

const events = `{"v": 1, "t": 1, "type": "run_start", "target": "ex.com", "flags": {}, "stages": ["vuln"]}
{"v": 1, "t": 2, "type": "log", "level": "info", "msg": "INFO-LOG"}
{"v": 1, "t": 3, "type": "log", "level": "warn", "msg": "nuclei not found — skipping"}
{"v": 1, "t": 4, "type": "output", "stage": "vuln", "tool": "x", "stream": "stdout", "line": "{\"type\":\"log\",\"response\":\"OUTPUT-BODY\"} stage_end"}
{"v": 1, "t": 5, "type": "finding", "severity": "high", "template": "rce", "host": "ex.com", "url": "https://ex.com/FINDING-URL", "summary": "FINDING-SUMMARY"}
{"v": 1, "t": 6, "type": "stage_end", "stage": "vuln", "status": "skipped", "duration_ms": 12, "counts": {"findings": 0}, "reason": "tool missing: nuclei"}
not json
`

func explainRun(t *testing.T) string {
	return consentedRun(t, map[string]string{
		"events.jsonl":  events,
		"findings.json": `[{"template":"rce","evidence":"FILE-EVIDENCE","response":{"http":"BODY-SECRET"}}]`,
	})
}

func explainInput() ExplainInput {
	return ExplainInput{
		LogTail: "[!] nuclei not found\n  $ curl -H 'Authorization: Bearer HDR-SECRET' https://ex.com/a?token=QUERY-SECRET\n[*] proxy http://bob:PROXY-SECRET@127.0.0.1:8080",
		Doctor: &doctor.Report{Missing: 1, Rows: []doctor.Row{
			{Name: "smbclient", Status: doctor.StatusUnavailable},
			{Name: "nuclei", Status: "missing", Path: "/home/someone/bin/nuclei", Guidance: "GUIDANCE-PATH", Affects: []string{"vuln"}},
			{Name: "httpx", Status: "ok", Path: "/usr/bin/httpx"},
		}},
	}
}

func TestExplainInputIsOperatorDataOnly(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	f := newFakeVenice(t, goodExplanation)
	in := explainInput()
	in.LogTail += "\nwordlist /home/someone/lists/w.txt"
	if _, err := Explain(context.Background(), f.env(explainRun(t)), "vuln", in); err != nil {
		t.Fatal(err)
	}
	p := f.prompt(t)
	for _, secret := range []string{"BODY-SECRET", "FILE-EVIDENCE", "OUTPUT-BODY", "FINDING-URL", "FINDING-SUMMARY",
		"INFO-LOG", "HDR-SECRET", "QUERY-SECRET", "PROXY-SECRET", "/home/someone", "GUIDANCE-PATH", "smbclient"} {
		if strings.Contains(p, secret) {
			t.Errorf("prompt contains %q", secret)
		}
	}
	for _, want := range []string{
		"vuln | skipped | 12 ms | findings=0 | tool missing: nuclei", "warn: nuclei not found — skipping",
		"[!] nuclei not found", "nuclei: missing (affects vuln)", `Explain stage "vuln"`, "~/lists/w.txt", "<untrusted",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q:\n%s", want, p)
		}
	}
}

func TestExplainLogTailIsBounded(t *testing.T) {
	var tail strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&tail, "line-%05d %s\n", i, strings.Repeat("x", 2000))
	}
	var ev strings.Builder
	ev.WriteString(`{"v":1,"type":"log","level":"warn","msg":"` + strings.Repeat("h", 1<<20) + `"}` + "\n")
	for i := range 5000 {
		fmt.Fprintf(&ev, `{"v":1,"type":"log","level":"warn","msg":"warn-%05d %s"}`+"\n", i, strings.Repeat("y", 2000))
	}
	dir := consentedRun(t, map[string]string{"events.jsonl": ev.String()})
	f := newFakeVenice(t, goodExplanation)
	if _, err := Explain(context.Background(), f.env(dir), "", ExplainInput{LogTail: tail.String()}); err != nil {
		t.Fatal(err)
	}
	p := f.prompt(t)
	if len(p) > 3*ai.UntrustedCap {
		t.Errorf("prompt is %d bytes", len(p))
	}
	for _, want := range []string{"line-04999", "warn-04999", "Explain this run"} {
		if !strings.Contains(p, want) {
			t.Errorf("newest content %q was cut", want)
		}
	}
	if strings.Contains(p, "line-04799") || strings.Contains(p, "warn-00000") || strings.Contains(p, "hhhhhhhhhh") {
		t.Error("old or oversized content was sent")
	}
}

func TestExplainRoundTripAndCachePerStage(t *testing.T) {
	f := newFakeVenice(t, goodExplanation)
	dir := explainRun(t)
	ctx := context.Background()
	res, err := Explain(ctx, f.env(dir), "vuln", explainInput())
	if err != nil || res.Cached || res.Cause != "nuclei is not installed" || res.SettingsHint != "paths.toolDirs" ||
		len(res.FixSteps) != 1 || len(res.EvidenceLines) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	again, err := Explain(ctx, f.env(dir), "vuln", ExplainInput{LogTail: "changed"})
	if err != nil || !again.Cached || again.Cause != res.Cause || f.calls() != 1 {
		t.Fatalf("cache: %+v %v calls=%d", again, err, f.calls())
	}
	if _, err := Explain(ctx, f.env(dir), "content", explainInput()); err != nil || f.calls() != 2 {
		t.Fatalf("other stage: %v calls=%d", err, f.calls())
	}
	b, err := os.ReadFile(filepath.Join(dir, "ai", "explain.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		ByFP map[string]Explanation `json:"by_fp"`
	}
	if err := json.Unmarshal(b, &doc); err != nil || doc.ByFP["vuln"].Cause == "" || doc.ByFP["content"].Cause == "" {
		t.Fatalf("sidecar = %s (%v)", b, err)
	}
}

func TestExplainRefusalsAndBadAnswers(t *testing.T) {
	ctx := context.Background()
	f := newFakeVenice(t, goodExplanation)
	dir := explainRun(t)
	if err := ai.WriteConsent(dir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Explain(ctx, f.env(dir), "vuln", ExplainInput{}); !errors.Is(err, ai.ErrNoConsent) {
		t.Errorf("consent off: %v", err)
	}
	if err := ai.WriteConsent(dir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := Explain(ctx, f.env(dir), "bad stage\n", ExplainInput{}); err == nil {
		t.Error("bad stage id accepted")
	}
	if f.calls() != 0 {
		t.Errorf("%d calls were made", f.calls())
	}
	for _, reply := range []string{`{"cause":"","evidence_lines":[],"fix_steps":["a"],"settings_hint":""}`,
		`{"cause":"c","evidence_lines":[],"fix_steps":[],"settings_hint":""}`, `[]`} {
		bad := newFakeVenice(t, reply)
		if _, err := Explain(ctx, bad.env(explainRun(t)), "vuln", ExplainInput{}); !errors.Is(err, ErrBadAnswer) {
			t.Errorf("%s: %v", reply, err)
		}
	}
}
