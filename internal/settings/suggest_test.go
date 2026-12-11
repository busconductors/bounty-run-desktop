package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSuggestedToolDirs(t *testing.T) {
	home := t.TempDir()
	goBin := filepath.Join(home, "go", "bin")
	local := filepath.Join(home, ".local", "bin")
	gobinEnv := filepath.Join(home, "custom")
	for _, d := range []string{goBin, local, gobinEnv} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	got := SuggestedToolDirs(env(map[string]string{"PATH": "/usr/bin"}), home, nil)
	if want := []string{goBin, local}; !reflect.DeepEqual(got, want) {
		t.Errorf("defaults = %v, want %v", got, want)
	}
	got = SuggestedToolDirs(env(map[string]string{"GOBIN": gobinEnv, "PATH": "/usr/bin" + string(os.PathListSeparator) + local + "/"}), home, []string{goBin})
	if want := []string{gobinEnv}; !reflect.DeepEqual(got, want) {
		t.Errorf("filtered = %v, want %v", got, want)
	}
	got = SuggestedToolDirs(env(map[string]string{"GOPATH": filepath.Join(home, "nope")}), home, nil)
	if want := []string{local}; !reflect.DeepEqual(got, want) {
		t.Errorf("missing gopath = %v, want %v", got, want)
	}
	if got := SuggestedToolDirs(env(nil), "", nil); got == nil || len(got) != 0 {
		t.Errorf("empty = %#v", got)
	}
}
