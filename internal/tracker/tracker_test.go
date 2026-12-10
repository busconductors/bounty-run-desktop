package tracker

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const fp = "0123456789ab"

// fake records every argv and answers out.
type fake struct {
	calls [][]string
	out   string
	err   error
}

func (f *fake) run(args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	return []byte(f.out), f.err
}

func TestListParsesEngineJSON(t *testing.T) {
	f := &fake{out: `[{"id":3,"target_id":1,"title":"CORS","severity":"low","url":"https://a.ex.com/","template":"cors",
		"status":"duplicate","bounty":0.0,"notes":"seen","created":"2026-01-01T00:00:00","fingerprint":"0123456789ab",
		"first_seen":"2026-01-01T00:00:00","last_seen":"2026-02-01T00:00:00","seen_count":2,"domain":"ex.com"},
		{"id":4,"title":"old","fingerprint":null,"notes":null,"domain":"ex.com"}]`}
	rows, err := New(f.run).List("ex.com")
	if err != nil || len(rows) != 2 {
		t.Fatalf("%+v %v", rows, err)
	}
	r := rows[0]
	if r.Fingerprint != fp || r.Status != "duplicate" || r.Notes != "seen" || r.SeenCount != 2 || r.Domain != "ex.com" {
		t.Fatalf("%+v", r)
	}
	if want := []string{"track", "list", "--json", "--target=ex.com"}; !slices.Equal(f.calls[0], want) {
		t.Fatalf("argv = %q", f.calls[0])
	}
}

func TestListRejectsNonJSON(t *testing.T) {
	if _, err := New((&fake{out: "no findings"}).run).List("ex.com"); err == nil {
		t.Fatal("text output was accepted")
	}
}

func TestSetStatusUsesFingerprintAndTarget(t *testing.T) {
	f := &fake{out: "updated #3\n"}
	if err := New(f.run).SetStatus("ex.com", fp, "submitted"); err != nil {
		t.Fatal(err)
	}
	want := []string{"track", "update", "--fp", fp, "--target=ex.com", "--status", "submitted"}
	if len(f.calls) != 1 || !slices.Equal(f.calls[0], want) {
		t.Fatalf("argv = %q", f.calls)
	}
}

func TestSetStatusRefusesBadInput(t *testing.T) {
	f := &fake{}
	c := New(f.run)
	for _, bad := range [][3]string{
		{"ex.com", "CORS reflects origin", "submitted"}, // a title is never an id
		{"ex.com", "--id=1", "submitted"},
		{"ex.com", fp, "done"},
		{"", fp, "submitted"},
	} {
		if err := c.SetStatus(bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("engine was run: %q", f.calls)
	}
}

func TestSetStatusReportsEngineFailure(t *testing.T) {
	f := &fake{err: errors.New("exit status 1: error: no finding with fingerprint")}
	if err := New(f.run).SetStatus("ex.com", fp, "submitted"); err == nil || !strings.Contains(err.Error(), "no finding") {
		t.Fatalf("%v", err)
	}
}

// The wrapper against the vendored engine, with a throwaway database.
func TestAgainstVendoredEngine(t *testing.T) {
	script, _ := filepath.Abs("../../third_party/bounty-run/bounty_run.py")
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	data := t.TempDir()
	run := func(args ...string) ([]byte, error) {
		cmd := exec.Command(python, append([]string{"-B", script}, args...)...)
		cmd.Env = append(os.Environ(), "BOUNTY_RUN_DATA="+data)
		return cmd.Output()
	}
	if _, err := run("track", "--help"); err != nil {
		t.Skipf("the engine does not start here: %v", err)
	}
	if _, err := run("track", "add-finding", "ex.com", "--title=CORS", "--severity=low"); err != nil {
		t.Fatal(err)
	}
	c := New(run)
	rows, err := c.List("ex.com")
	if err != nil || len(rows) != 1 || rows[0].Status != "new" || rows[0].Domain != "ex.com" {
		t.Fatalf("%+v %v", rows, err)
	}
	if err := c.SetStatus("ex.com", fp, "submitted"); err == nil {
		t.Fatal("an unknown fingerprint was updated")
	}
}

func TestSetNotesUsesFingerprint(t *testing.T) {
	f := &fake{}
	if err := New(f.run).SetNotes("ex.com", fp, "-- a note"); err != nil {
		t.Fatal(err)
	}
	want := []string{"track", "update", "--fp", fp, "--target=ex.com", "--notes=-- a note"}
	if len(f.calls) != 1 || !slices.Equal(f.calls[0], want) {
		t.Fatalf("argv = %q", f.calls)
	}
	if err := New(f.run).SetNotes("ex.com", "title", "x"); err == nil || len(f.calls) != 1 {
		t.Fatal("a title was accepted as an id")
	}
}
