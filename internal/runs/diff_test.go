package runs

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// The shape `bounty-run diff --json` prints (runner/rundiff.py).
const diffJSON = `{"target_a":"ex.com","target_b":"ex.com",
"new":[{"fingerprint":"aaaaaaaaaaaa","severity":"high","template":"cors","name":"CORS","url":"https://ex.com/","host":"ex.com","first_seen":"2025-01-01","last_seen":"2025-02-01"}],
"resolved":[{"fingerprint":"bbbbbbbbbbbb","severity":"low","template":"tls:weak","name":null,"url":null,"host":null}],
"persisting":[],
"severity_changed":[{"fingerprint":"cccccccccccc","severity":"high","template":"x","name":"X","url":"u","host":"h","old_severity":"low","new_severity":"high"}]}`

func TestDiffParsesEngineJSON(t *testing.T) {
	var got []string
	res, err := Diff(func(args ...string) ([]byte, error) {
		got = args
		return []byte(diffJSON), nil
	}, "/o/ex.com/20250101-000000", "/o/ex.com/20250201-000000")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"diff", "/o/ex.com/20250101-000000", "/o/ex.com/20250201-000000", "--json"}
	if !slices.Equal(got, want) {
		t.Fatalf("argv = %q", got)
	}
	if res.TargetA != "ex.com" || res.TargetB != "ex.com" || len(res.New) != 1 || len(res.Resolved) != 1 || len(res.Persisting) != 0 || len(res.SeverityChanged) != 1 {
		t.Fatalf("%+v", res)
	}
	if e := res.New[0]; e.Fingerprint != "aaaaaaaaaaaa" || e.Severity != "high" || e.Template != "cors" || e.Name != "CORS" ||
		e.URL != "https://ex.com/" || e.Host != "ex.com" || e.FirstSeen != "2025-01-01" || e.LastSeen != "2025-02-01" {
		t.Fatalf("%+v", e)
	}
	if e := res.SeverityChanged[0]; e.OldSeverity != "low" || e.NewSeverity != "high" {
		t.Fatalf("%+v", e)
	}
	// The frontend iterates every bucket.
	if res.Persisting == nil {
		t.Fatal("an empty bucket is nil")
	}
}

// The older run is always the first argument, whichever was picked first.
func TestDiffOrdersTheRunsByStamp(t *testing.T) {
	for _, c := range [][2]string{
		{"/o/t/20250201-000000", "/o/t/20250101-000000"},
		{"/o/t/20250101-000000-2", "/o/t/20250101-000000"},
		{"/o/t/20250101-000000-10", "/o/t/20250101-000000-9"},
	} {
		var got []string
		if _, err := Diff(func(args ...string) ([]byte, error) { got = args; return []byte(diffJSON), nil }, c[0], c[1]); err != nil {
			t.Fatal(err)
		}
		if got[1] != c[1] || got[2] != c[0] {
			t.Errorf("Diff(%q, %q): argv = %q", c[0], c[1], got)
		}
	}
}

func TestDiffSurfacesEngineErrors(t *testing.T) {
	_, err := Diff(func(...string) ([]byte, error) {
		return nil, errors.New("exit status 2: error: runs are for different targets (a.com vs b.com); pass --force to compare anyway")
	}, "/o/a.com/1", "/o/b.com/2")
	if err == nil || !strings.Contains(err.Error(), "different targets (a.com vs b.com)") {
		t.Fatal(err)
	}
	for _, out := range []string{"not json", `{}`, `{"new":[]}`} {
		if _, err := Diff(func(...string) ([]byte, error) { return []byte(out), nil }, "/o/a/1", "/o/a/2"); err == nil {
			t.Errorf("accepted %q", out)
		}
	}
	if _, err := Diff(func(...string) ([]byte, error) { t.Fatal("ran"); return nil, nil }, "/o/a/1", "/o/a/1"); err == nil {
		t.Fatal("a run was compared with itself")
	}
}
