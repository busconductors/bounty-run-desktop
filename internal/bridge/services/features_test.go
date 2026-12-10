package services

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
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
