package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/catalog"
	"github.com/busconductors/bounty-run/core/engine"
)

func TestLaunchParsePolicyDiffsWithoutPersisting(t *testing.T) {
	store, _, bodies := featureFixture(t, `{"program_name":"Acme","scope_allow":[],"scope_deny":["blog.ex.com"],`+
		`"headers":["X-Bug-Bounty: POLICY-HEADER"],"rate_limit":0,"intensity":"intrusive","skip_stages":[]}`)
	saved, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cat := catalog.New(catalog.Config{Root: root, EngineBin: "bounty-run", Exec: func(_ string, args ...string) ([]byte, error) {
		if args[1] == "stages" {
			return []byte(`{"schema":1,"stages":[{"id":"vuln","num":1,"title":"NUCLEI","tier":"active","opt_in":false,"parent":null}]}`), nil
		}
		return []byte(`{"schema":1,"tools":[]}`), nil
	}})
	l := &Launch{cat: cat, store: store}
	req := catalog.Request{
		Options: engine.Options{Target: "ex.com", Intensity: "active", Headers: []string{"Authorization: FORM-HEADER"}},
		Stages:  []string{"vuln"},
	}
	res, err := l.ParsePolicy(context.Background(), req, "No testing of blog.ex.com. Send X-Bug-Bounty.")
	if err != nil {
		t.Fatal(err)
	}
	raised := map[string]bool{}
	for _, c := range res.Changes {
		raised[c.Field] = c.Raises
	}
	if len(res.Changes) != 4 || !raised["intensity"] || raised["scopeDeny"] || raised["headers"] {
		t.Fatalf("%+v", res.Changes)
	}
	if body := (*bodies)[0]; !strings.Contains(body, `"model":"prose-model"`) || strings.Contains(body, "FORM-HEADER") {
		t.Errorf("request: %s", body)
	}
	after, err := os.ReadFile(store.Path())
	if err != nil || string(after) != string(saved) {
		t.Fatalf("settings changed: %v", err)
	}
	for _, dir := range []string{root, filepath.Dir(store.Path())} {
		_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				if b, _ := os.ReadFile(path); strings.Contains(string(b), "POLICY-HEADER") {
					t.Errorf("%s holds a header value", path)
				}
			}
			return nil
		})
	}
	s := store.Get()
	s.AI.Enabled = false
	if _, err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ParsePolicy(context.Background(), req, "x"); !errors.Is(err, ai.ErrDisabled) || len(*bodies) != 1 {
		t.Fatalf("AI off: %v", err)
	}
}
