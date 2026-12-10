package ai

import (
	"os"
	"path/filepath"
	"testing"
)

func runDirWith(t *testing.T, runJSON string) string {
	t.Helper()
	dir := t.TempDir()
	if runJSON != "" {
		if err := os.WriteFile(filepath.Join(dir, "run.json"), []byte(runJSON), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const redactedRun = `{"flags":{"evidence_unredacted":false}}`

func TestConsentDefaultsOff(t *testing.T) {
	dir := runDirWith(t, redactedRun)
	if on, err := ReadConsent(dir); on || err != nil {
		t.Fatalf("on=%v err=%v", on, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ai")); !os.IsNotExist(err) {
		t.Fatal("reading consent created files")
	}
}

func TestConsentRoundTrip(t *testing.T) {
	dir := runDirWith(t, redactedRun)
	for _, want := range []bool{true, false} {
		if err := WriteConsent(dir, want); err != nil {
			t.Fatal(err)
		}
		if on, err := ReadConsent(dir); on != want || err != nil {
			t.Fatalf("on=%v want=%v err=%v", on, want, err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "ai", "consent.json"))
	if doc := decode(t, b); doc["v"] != float64(1) || doc["allow"] != false || len(doc) != 2 {
		t.Fatalf("consent.json = %s", b)
	}
}

func TestConsentFailsClosed(t *testing.T) {
	for _, content := range []string{`nonsense`, `{"v":2,"allow":true}`, `{"allow":true}`} {
		dir := runDirWith(t, redactedRun)
		_ = os.MkdirAll(filepath.Join(dir, "ai"), 0o700)
		_ = os.WriteFile(filepath.Join(dir, "ai", "consent.json"), []byte(content), 0o600)
		if on, _ := ReadConsent(dir); on {
			t.Errorf("%s granted consent", content)
		}
	}
}

func TestUnredactedEvidence(t *testing.T) {
	for runJSON, want := range map[string]bool{
		redactedRun:                              false,
		`{"flags":{"evidence_unredacted":true}}`: true,
		// Anything that cannot be shown to be redacted counts as unredacted.
		"":                                      true,
		`nonsense`:                              true,
		`{}`:                                    true,
		`{"flags":{}}`:                          true,
		`{"flags":{"evidence_unredacted":"x"}}`: true,
	} {
		if got := UnredactedEvidence(runDirWith(t, runJSON)); got != want {
			t.Errorf("%q: unredacted = %v", runJSON, got)
		}
	}
}

func TestAuthorize(t *testing.T) {
	redactedDir := runDirWith(t, redactedRun)
	rawDir := runDirWith(t, `{"flags":{"evidence_unredacted":true}}`)
	check := func(name string, dir string, enabled, sendBodies, wantBodies bool, want error) {
		t.Helper()
		if err := Authorize(dir, Policy{Enabled: enabled, SendBodies: sendBodies}, wantBodies); err != want {
			t.Errorf("%s: %v", name, err)
		}
	}
	check("disabled", redactedDir, false, true, false, ErrDisabled)
	check("no consent", redactedDir, true, true, false, ErrNoConsent)
	_ = WriteConsent(redactedDir, true)
	_ = WriteConsent(rawDir, true)
	check("metadata", redactedDir, true, false, false, nil)
	check("bodies off", redactedDir, true, false, true, ErrBodiesDisabled)
	check("bodies on", redactedDir, true, true, true, nil)
	check("unredacted metadata", rawDir, true, true, false, nil)
	check("unredacted bodies", rawDir, true, true, true, ErrUnredacted)
}
