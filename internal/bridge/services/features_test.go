package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/doctor"
	"github.com/busconductors/bounty-run-desktop/internal/runs"
	"github.com/busconductors/bounty-run-desktop/internal/settings"
)

// featureFixture is a saved, enabled AI configuration with a key, pointed at a
// fake provider that answers reply. bodies collects the request bodies.
func featureFixture(t *testing.T, reply string) (*settings.Store, string, *[]string) {
	t.Helper()
	bodies := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*bodies = append(*bodies, string(b))
		out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": reply}}}})
		_, _ = w.Write(out)
	}))
	t.Cleanup(srv.Close)
	svc, root := aiFixture(t, func(a *settings.AI) {
		a.Enabled, a.Endpoint = true, srv.URL
		a.Model.Fast, a.Model.Prose = "fast-model", "prose-model"
	})
	if _, err := svc.SetKey("venice", testKey); err != nil {
		t.Fatal(err)
	}
	return svc.store, root, bodies
}

func TestReportsDraftSummary(t *testing.T) {
	store, dir, bodies := featureFixture(t, `{"paragraphs":["a","b","c"],"top_risks":["1","2","3"],"tone":"bounty-triage"}`)
	if err := os.WriteFile(filepath.Join(dir, "run_state.json"), []byte(`{"v":1,"target":"ex.com"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var regen []string
	r := &Reports{
		store:  store,
		runDir: func(string) (string, error) { return dir, nil },
		engine: func(args ...string) ([]byte, error) {
			// The sidecar must be in place before the report is rebuilt.
			if _, err := os.Stat(filepath.Join(dir, "ai", "summary.json")); err != nil {
				return nil, err
			}
			regen = args
			return []byte(`{"ok":true,"outputs":[]}`), nil
		},
	}
	if _, err := r.DraftSummary(context.Background(), dir, "bounty-triage"); !errors.Is(err, ai.ErrNoConsent) {
		t.Fatalf("consent off: %v", err)
	}
	if len(*bodies) != 0 || regen != nil {
		t.Fatal("something ran without consent")
	}
	if err := ai.WriteConsent(dir, true); err != nil {
		t.Fatal(err)
	}
	res, err := r.DraftSummary(context.Background(), dir, "bounty-triage")
	if err != nil || len(res.Paragraphs) != 3 || res.Model != "prose-model" {
		t.Fatalf("%+v %v", res, err)
	}
	if len(*bodies) != 1 || !strings.Contains((*bodies)[0], `"model":"prose-model"`) {
		t.Fatalf("requests = %q", *bodies)
	}
	if len(regen) != 3 || regen[0] != "report" || regen[1] != dir {
		t.Fatalf("regen = %q", regen)
	}
	noKeyOnDisk(t, dir)
}

type nopEmitter struct{}

func (nopEmitter) Emit(string, any) {}

func TestRunsExplain(t *testing.T) {
	store, _, bodies := featureFixture(t, `{"cause":"c","evidence_lines":[],"fix_steps":["f"],"settings_hint":""}`)
	root := t.TempDir()
	svc, err := runs.New(runs.Config{Root: root, Emitter: nopEmitter{}})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "ex.com", "20250101-000000")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&log, "engine-line-%04d\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "engine.log"), []byte(log.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &Runs{svc: svc, store: store, doctor: func() (doctor.Report, error) {
		return doctor.Report{}, errors.New("doctor unavailable")
	}}
	ctx := context.Background()
	if _, err := r.Explain(ctx, dir, "vuln"); !errors.Is(err, ai.ErrNoConsent) {
		t.Fatalf("consent off: %v", err)
	}
	if err := ai.WriteConsent(dir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Explain(ctx, "/etc", "vuln"); err == nil {
		t.Fatal("a dir outside the outputs root was accepted")
	}
	// A failed tool check does not stop the explanation.
	res, err := r.Explain(ctx, dir, "vuln")
	if err != nil || res.Cause != "c" {
		t.Fatalf("%+v %v", res, err)
	}
	if len(*bodies) != 1 {
		t.Fatalf("%d requests", len(*bodies))
	}
	body := (*bodies)[0]
	if !strings.Contains(body, `"model":"fast-model"`) || !strings.Contains(body, "engine-line-0999") ||
		!strings.Contains(body, "engine-line-0800") || strings.Contains(body, "engine-line-0799") {
		t.Errorf("want the fast model and the last 200 log lines:\n%.600s", body)
	}
}

func TestReportsFillNarratives(t *testing.T) {
	store, root, bodies := featureFixture(t, `{"results":[{"template":"cors","description":"","impact":"i","remediation":"r"},`+
		`{"template":"exposed-x","description":"","impact":"i","remediation":"r"}]}`)
	dir := t.TempDir()
	findingRun(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "findings.json"),
		[]byte(`[{"severity":"high","template":"exposed-x","name":"X","host":"ex.com","url":"https://ex.com/"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var regen []string
	resolve := func(string) (string, error) { return dir, nil }
	r := &Reports{
		store: store, root: root, runDir: resolve,
		engine: func(args ...string) ([]byte, error) {
			// The overlay must be in place before the report is rebuilt.
			if _, err := os.Stat(filepath.Join(dir, "ai", "narrative.json")); err != nil {
				return nil, err
			}
			regen = args
			return []byte(`{"ok":true,"outputs":[]}`), nil
		},
	}
	if _, err := r.FillNarratives(context.Background(), dir); !errors.Is(err, ai.ErrNoConsent) || len(*bodies) != 0 || regen != nil {
		t.Fatalf("consent off: %v", err)
	}
	if err := ai.WriteConsent(dir, true); err != nil {
		t.Fatal(err)
	}
	res, err := r.FillNarratives(context.Background(), dir)
	if err != nil || res.Findings != 1 || res.Model != "prose-model" {
		t.Fatalf("%+v %v", res, err)
	}
	if len(regen) != 3 || regen[0] != "report" || regen[1] != dir {
		t.Fatalf("regen = %q", regen)
	}
	// The cross-run cache is under the outputs root.
	if _, err := os.Stat(filepath.Join(root, "ai", "template-narratives.json")); err != nil {
		t.Fatal(err)
	}
	noKeyOnDisk(t, root)
	noKeyOnDisk(t, dir)
}

// twoRuns makes two run directories of one target under a fresh root.
func twoRuns(t *testing.T) (*runs.Service, string, string) {
	t.Helper()
	root := t.TempDir()
	svc, err := runs.New(runs.Config{Root: root, Emitter: nopEmitter{}})
	if err != nil {
		t.Fatal(err)
	}
	older := filepath.Join(root, "ex.com", "20250101-000000")
	newer := filepath.Join(root, "ex.com", "20250201-000000")
	for _, d := range []string{older, newer} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return svc, older, newer
}

func TestRunsDiffNeedsNoAI(t *testing.T) {
	svc, older, newer := twoRuns(t)
	var argv []string
	r := &Runs{svc: svc, engine: func(args ...string) ([]byte, error) {
		argv = args
		return []byte(`{"target_a":"ex.com","target_b":"ex.com","new":[],"resolved":[],"persisting":[],"severity_changed":[]}`), nil
	}}
	// No settings store, no consent: the diff must not touch either.
	res, err := r.Diff(newer, older)
	if err != nil || res.TargetA != "ex.com" {
		t.Fatalf("%+v %v", res, err)
	}
	if len(argv) != 4 || argv[1] != older || argv[2] != newer {
		t.Fatalf("argv = %q", argv)
	}
	argv = nil
	for _, bad := range [][2]string{{older, "/etc"}, {"/etc", newer}} {
		if _, err := r.Diff(bad[0], bad[1]); err == nil || argv != nil {
			t.Fatal("a dir outside the outputs root was compared")
		}
	}
}

func TestRunsDraftRetest(t *testing.T) {
	store, _, bodies := featureFixture(t, `{"paragraphs":["a","b"]}`)
	svc, older, newer := twoRuns(t)
	r := &Runs{svc: svc, store: store, engine: func(...string) ([]byte, error) {
		return []byte(`{"target_a":"ex.com","target_b":"ex.com","new":[{"template":"cors","severity":"high"}],` +
			`"resolved":[],"persisting":[],"severity_changed":[]}`), nil
	}}
	ctx := context.Background()
	if _, err := r.DraftRetest(ctx, newer, older); !errors.Is(err, ai.ErrNoConsent) || len(*bodies) != 0 {
		t.Fatalf("consent off: %v", err)
	}
	for _, d := range []string{older, newer} {
		if err := ai.WriteConsent(d, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.DraftRetest(ctx, older, "/etc"); err == nil || len(*bodies) != 0 {
		t.Fatal("a dir outside the outputs root was accepted")
	}
	res, err := r.DraftRetest(ctx, newer, older)
	if err != nil || res.Model != "prose-model" {
		t.Fatalf("%+v %v", res, err)
	}
	// The letter belongs to the newer run, whichever was picked first.
	if res.Path != filepath.Join(newer, "ai", "retest-20250101-000000.md") {
		t.Fatalf("path = %q", res.Path)
	}
	if len(*bodies) != 1 || !strings.Contains((*bodies)[0], `"model":"prose-model"`) {
		t.Fatalf("requests = %q", *bodies)
	}
	noKeyOnDisk(t, newer)
}

// A run whose report cannot be rebuilt is refused before anything is paid for.
func TestReportsFillNarrativesNeedsRunState(t *testing.T) {
	store, root, bodies := featureFixture(t, `{"results":[{"template":"exposed-x","description":"","impact":"i","remediation":"r"}]}`)
	dir := t.TempDir()
	findingRun(t, dir)
	if err := os.Remove(filepath.Join(dir, "run_state.json")); err != nil {
		t.Fatal(err)
	}
	if err := ai.WriteConsent(dir, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "findings.json"),
		[]byte(`[{"severity":"high","template":"exposed-x","name":"X","host":"ex.com","url":"https://ex.com/"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &Reports{store: store, root: root, runDir: func(string) (string, error) { return dir, nil },
		engine: func(...string) ([]byte, error) { return nil, errors.New("run predates report regeneration") }}
	if _, err := r.FillNarratives(context.Background(), dir); err == nil || len(*bodies) != 0 {
		t.Fatalf("%d requests, %v", len(*bodies), err)
	}
}
