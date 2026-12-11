package settings

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAddToolDirPersistsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, b := t.TempDir(), t.TempDir()
	for _, d := range []string{a, b, a} {
		if err := st.AddToolDir(d); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := reopened.ToolDirs(), []string{a, b}; !slices.Equal(got, want) {
		t.Fatalf("tool dirs = %v, want %v", got, want)
	}
}

func TestAddToolDirRejects(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddToolDir(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("a directory that does not exist was accepted")
	}
	root := t.TempDir()
	for i := range maxToolDirs {
		d := filepath.Join(root, string(rune('a'+i)))
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := st.AddToolDir(d); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.AddToolDir(t.TempDir()); err == nil || len(st.ToolDirs()) != maxToolDirs {
		t.Errorf("full list: err=%v len=%d", err, len(st.ToolDirs()))
	}
}
