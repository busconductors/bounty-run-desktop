package services

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/findings"
	"github.com/busconductors/bounty-run-desktop/internal/settings"
	"github.com/busconductors/bounty-run-desktop/internal/tracker"
)

const moneyFP = "0123456789ab"

// fakeTrack records the engine argv and lists one tracked row.
type fakeTrack struct{ calls [][]string }

func (f *fakeTrack) run(args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	if args[1] == "list" {
		return []byte(`[{"fingerprint":"0123456789ab","domain":"ex.com","status":"new","notes":"mine","seen_count":1}]`), nil
	}
	return []byte("updated #1\n"), nil
}

func (f *fakeTrack) updates() (out [][]string) {
	for _, c := range f.calls {
		if c[1] == "update" {
			out = append(out, c)
		}
	}
	return out
}

// findingRun adds one finding with stored evidence to dir.
func findingRun(t *testing.T, dir string) {
	t.Helper()
	for name, content := range map[string]string{
		"findings.json":       `[{"severity":"high","template":"cors","name":"CORS","host":"ex.com","url":"https://ex.com/"}]`,
		"findings.index.json": `["0123456789ab"]`,
		"run_state.json":      `{"v":1,"target":"ex.com"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "evidence", moneyFP, "1"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func findingsService(store *settings.Store, dir string, track *fakeTrack) *Findings {
	resolve := func(string) (string, error) { return dir, nil }
	return &Findings{svc: findings.New(resolve), store: store, runDir: resolve, tracker: tracker.New(track.run)}
}

func TestFindingsDraftSubmissionAndMarkSubmitted(t *testing.T) {
	store, dir, bodies := featureFixture(t, `{"title":"T","summary":"S","cvss_vector":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:L/I:N/A:N",`+
		`"severity_rationale":"R","steps":["a"],"impact":"I","remediation":"M","references":[]}`)
	findingRun(t, dir)
	s := store.Get()
	s.AI.Model.Critical = "critical-model"
	if _, err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	track := &fakeTrack{}
	f := findingsService(store, dir, track)
	ctx := context.Background()
	if _, err := f.DraftSubmission(ctx, dir, moneyFP, false, false); !errors.Is(err, ai.ErrNoConsent) || len(*bodies) != 0 {
		t.Fatalf("consent off: %v", err)
	}
	if err := ai.WriteConsent(dir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.DraftSubmission(ctx, dir, "ffffffffffff", false, false); err == nil || len(*bodies) != 0 {
		t.Fatal("an unknown finding was drafted")
	}
	res, err := f.DraftSubmission(ctx, dir, moneyFP, false, false)
	if err != nil || res.Title != "T" || res.Model != "prose-model" {
		t.Fatalf("%+v %v", res, err)
	}
	// A high finding goes to the critical model only when asked.
	res, err = f.DraftSubmission(ctx, dir, moneyFP, true, false)
	if err != nil || res.Model != "critical-model" || !strings.Contains((*bodies)[1], `"model":"critical-model"`) {
		t.Fatalf("%+v %v", res, err)
	}
	path, err := f.ExportSubmission(dir, moneyFP)
	if err != nil || filepath.Base(path) != "submission-"+moneyFP+".md" {
		t.Fatal(path, err)
	}
	noKeyOnDisk(t, dir)
	if len(track.updates()) != 0 {
		t.Fatalf("drafting changed the tracker: %q", track.updates())
	}
	tr := &Tracker{runDir: f.runDir, tracker: f.tracker}
	if err := tr.SetStatus(dir, moneyFP, "submitted"); err != nil {
		t.Fatal(err)
	}
	want := []string{"track", "update", "--fp", moneyFP, "--target=ex.com", "--status", "submitted"}
	if u := track.updates(); len(u) != 1 || !slices.Equal(u[0], want) {
		t.Fatalf("updates = %q", u)
	}
}

func TestRunTargetFallsBackToRunJSON(t *testing.T) {
	dir := t.TempDir()
	if _, err := runTarget(dir); err == nil {
		t.Fatal("a run without a target was accepted")
	}
	b, _ := json.Marshal(map[string]string{"target": "10.0.0.0/24"})
	if err := os.WriteFile(filepath.Join(dir, "run.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := runTarget(dir); err != nil || got != "10.0.0.0/24" {
		t.Fatal(got, err)
	}
}

func TestFindingsTriageAndAccept(t *testing.T) {
	store, dir, bodies := featureFixture(t, `{"results":[{"fp":"0123456789ab","priority":70,"bounty_class":"cors",`+
		`"rationale":"why","next_steps":["a","b"],"suggested_status":"triaged"}]}`)
	findingRun(t, dir)
	track := &fakeTrack{}
	f := findingsService(store, dir, track)
	ctx := context.Background()
	if _, err := f.Triage(ctx, dir); !errors.Is(err, ai.ErrNoConsent) || len(*bodies) != 0 {
		t.Fatalf("consent off: %v", err)
	}
	if err := ai.WriteConsent(dir, true); err != nil {
		t.Fatal(err)
	}
	res, err := f.Triage(ctx, dir)
	if err != nil || res.Entries[moneyFP].Priority != 70 {
		t.Fatalf("%+v %v", res, err)
	}
	if len(*bodies) != 2 || !strings.Contains((*bodies)[0], `"model":"fast-model"`) || !strings.Contains((*bodies)[1], `"model":"prose-model"`) {
		t.Fatalf("requests = %q", *bodies)
	}
	if len(track.updates()) != 0 {
		t.Fatalf("triage wrote to the tracker: %q", track.updates())
	}
	if err := f.AcceptTriage(dir, moneyFP); err != nil {
		t.Fatal(err)
	}
	// The user's own notes are kept.
	want := []string{"track", "update", "--fp", moneyFP, "--target=ex.com",
		"--notes=mine\nAI suggestion (triage): priority 70/100, cors. why Next: a; b."}
	if u := track.updates(); len(u) != 1 || !slices.Equal(u[0], want) {
		t.Fatalf("updates = %q", u)
	}
	if err := f.AcceptTriage(dir, "ffffffffffff"); err == nil || len(track.updates()) != 1 {
		t.Fatal("an unknown finding was accepted")
	}
}
