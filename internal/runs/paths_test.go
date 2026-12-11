package runs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func perm(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func TestOutputsRootIs0700(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("checks Unix permission bits and XDG paths")
	}
	t.Run("BOUNTY_OUTPUTS created 0700", func(t *testing.T) {
		want := filepath.Join(t.TempDir(), "a", "outputs")
		t.Setenv("BOUNTY_OUTPUTS", want)
		got, err := OutputsRoot()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("root = %q, want %q", got, want)
		}
		if p := perm(t, got); p != 0o700 {
			t.Fatalf("mode = %o, want 700", p)
		}
	})
	t.Run("existing loose dir tightened", func(t *testing.T) {
		want := filepath.Join(t.TempDir(), "outputs")
		if err := os.Mkdir(want, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(want, 0o777); err != nil {
			t.Fatal(err)
		}
		t.Setenv("BOUNTY_OUTPUTS", want)
		if _, err := OutputsRoot(); err != nil {
			t.Fatal(err)
		}
		if p := perm(t, want); p != 0o700 {
			t.Fatalf("mode = %o, want 700", p)
		}
	})
	t.Run("XDG_DATA_HOME", func(t *testing.T) {
		xdg := t.TempDir()
		t.Setenv("BOUNTY_OUTPUTS", "")
		t.Setenv("XDG_DATA_HOME", xdg)
		got, err := OutputsRoot()
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(xdg, "bounty-run", "outputs"); got != want {
			t.Fatalf("root = %q, want %q", got, want)
		}
		if p := perm(t, got); p != 0o700 {
			t.Fatalf("mode = %o, want 700", p)
		}
	})
	t.Run("XDG default under HOME", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BOUNTY_OUTPUTS", "")
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", home)
		got, err := OutputsRoot()
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(home, ".local", "share", "bounty-run", "outputs"); got != want {
			t.Fatalf("root = %q, want %q", got, want)
		}
	})
	t.Run("relative XDG_DATA_HOME ignored", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BOUNTY_OUTPUTS", "")
		t.Setenv("XDG_DATA_HOME", "rel/data")
		t.Setenv("HOME", home)
		got, err := OutputsRoot()
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(home, ".local", "share", "bounty-run", "outputs"); got != want {
			t.Fatalf("root = %q, want %q", got, want)
		}
	})
	t.Run("not a directory", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("BOUNTY_OUTPUTS", f)
		if _, err := OutputsRoot(); err == nil {
			t.Fatal("a regular file was accepted as outputs root")
		}
	})
}

func writeExe(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestEngineBinResolution(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	noPath := func(string) (string, error) { return "", exec.ErrNotFound }

	t.Run("BOUNTY_ENGINE_DIR wins", func(t *testing.T) {
		d := t.TempDir()
		writeExe(t, filepath.Join(d, engineName()))
		exe := filepath.Join(t.TempDir(), "app")
		writeExe(t, filepath.Join(filepath.Dir(exe), "engine", engineName()))
		got, err := resolveEngineBin(env(map[string]string{"BOUNTY_ENGINE_DIR": d}), exe, noPath)
		if err != nil || got != filepath.Join(d, engineName()) {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("BOUNTY_ENGINE_DIR missing file has no fallback", func(t *testing.T) {
		exe := filepath.Join(t.TempDir(), "app")
		writeExe(t, filepath.Join(filepath.Dir(exe), "engine", engineName()))
		lp := func(string) (string, error) { return "/usr/bin/bounty-run", nil }
		_, err := resolveEngineBin(env(map[string]string{"BOUNTY_ENGINE_DIR": t.TempDir()}), exe, lp)
		if err == nil {
			t.Fatal("missing engine under BOUNTY_ENGINE_DIR fell back")
		}
	})
	t.Run("exedir/engine", func(t *testing.T) {
		root := t.TempDir()
		exe := filepath.Join(root, "bin", "app")
		want := filepath.Join(root, "bin", "engine", engineName())
		writeExe(t, want)
		writeExe(t, filepath.Join(root, "lib", "bounty-run", "engine", engineName()))
		got, err := resolveEngineBin(env(nil), exe, noPath)
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	})
	t.Run("exedir/../lib/bounty-run/engine", func(t *testing.T) {
		root := t.TempDir()
		exe := filepath.Join(root, "bin", "app")
		want := filepath.Join(root, "lib", "bounty-run", "engine", engineName())
		writeExe(t, want)
		got, err := resolveEngineBin(env(nil), exe, noPath)
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	})
	t.Run("PATH fallback", func(t *testing.T) {
		exe := filepath.Join(t.TempDir(), "app")
		lp := func(name string) (string, error) {
			if name != engineName() {
				t.Fatalf("looked up %q", name)
			}
			return "/opt/x/bounty-run", nil
		}
		got, err := resolveEngineBin(env(nil), exe, lp)
		if err != nil || got != "/opt/x/bounty-run" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("nothing found", func(t *testing.T) {
		exe := filepath.Join(t.TempDir(), "app")
		_, err := resolveEngineBin(env(nil), exe, noPath)
		if !errors.Is(err, ErrEngineNotFound) {
			t.Fatalf("err = %v, want ErrEngineNotFound", err)
		}
	})
	t.Run("directory is not an engine", func(t *testing.T) {
		root := t.TempDir()
		exe := filepath.Join(root, "app")
		if err := os.MkdirAll(filepath.Join(root, "engine", engineName()), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := resolveEngineBin(env(nil), exe, noPath)
		if err == nil {
			t.Fatal("a directory was accepted as the engine")
		}
	})
	t.Run("EngineBin uses the environment", func(t *testing.T) {
		d := t.TempDir()
		writeExe(t, filepath.Join(d, engineName()))
		t.Setenv("BOUNTY_ENGINE_DIR", d)
		got, err := EngineBin()
		if err != nil || got != filepath.Join(d, engineName()) {
			t.Fatalf("got %q, %v", got, err)
		}
	})
}

// setGOOS applies another platform's path rules for the rest of the test.
func setGOOS(t *testing.T, v string) {
	t.Helper()
	old := goos
	goos = v
	t.Cleanup(func() { goos = old })
}

// Windows names the engine bounty-run.exe, and Go reports no execute bits there.
func TestEngineBinOnWindows(t *testing.T) {
	setGOOS(t, "windows")
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	noPath := func(string) (string, error) { return "", exec.ErrNotFound }
	write := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("MZ"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("BOUNTY_ENGINE_DIR", func(t *testing.T) {
		d := t.TempDir()
		want := filepath.Join(d, "bounty-run.exe")
		write(t, want)
		got, err := resolveEngineBin(env(map[string]string{"BOUNTY_ENGINE_DIR": d}), "", noPath)
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	})
	t.Run("exedir/engine", func(t *testing.T) {
		root := t.TempDir()
		want := filepath.Join(root, "engine", "bounty-run.exe")
		write(t, want)
		got, err := resolveEngineBin(env(nil), filepath.Join(root, "app.exe"), noPath)
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	})
	t.Run("PATH fallback", func(t *testing.T) {
		var looked string
		lp := func(name string) (string, error) { looked = name; return name, nil }
		if _, err := resolveEngineBin(env(nil), "", lp); err != nil || looked != "bounty-run.exe" {
			t.Fatalf("looked up %q, %v", looked, err)
		}
	})
}

// Windows keeps per-user application data under %LOCALAPPDATA%.
func TestOutputsRootOnWindows(t *testing.T) {
	setGOOS(t, "windows")
	check := func(t *testing.T, want string) {
		t.Helper()
		got, err := OutputsRoot()
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	}

	t.Run("LOCALAPPDATA, not XDG_DATA_HOME", func(t *testing.T) {
		local := t.TempDir()
		t.Setenv("BOUNTY_OUTPUTS", "")
		t.Setenv("XDG_DATA_HOME", t.TempDir())
		t.Setenv("LOCALAPPDATA", local)
		check(t, filepath.Join(local, "bounty-run", "outputs"))
	})
	t.Run("LOCALAPPDATA unset", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BOUNTY_OUTPUTS", "")
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("LOCALAPPDATA", "")
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		check(t, filepath.Join(home, "AppData", "Local", "bounty-run", "outputs"))
	})
	t.Run("BOUNTY_OUTPUTS wins", func(t *testing.T) {
		want := filepath.Join(t.TempDir(), "mine")
		t.Setenv("BOUNTY_OUTPUTS", want)
		t.Setenv("LOCALAPPDATA", t.TempDir())
		check(t, want)
	})
}

// The message has to say where the engine goes and how to get it there.
func TestEngineNotFoundExplainsItself(t *testing.T) {
	noPath := func(string) (string, error) { return "", exec.ErrNotFound }
	noEnv := func(string) string { return "" }
	for _, tc := range []struct {
		goos string
		want []string
	}{
		{"windows", []string{filepath.Join("engine", "bounty-run.exe"), "_internal", "windows-amd64-installer.exe"}},
		{"linux", []string{filepath.Join("engine", "bounty-run"), filepath.Join("lib", "bounty-run", "engine", "bounty-run"), ".deb", ".AppImage"}},
	} {
		setGOOS(t, tc.goos)
		root := t.TempDir()
		_, err := resolveEngineBin(noEnv, filepath.Join(root, "bin", "app"), noPath)
		if !errors.Is(err, ErrEngineNotFound) {
			t.Fatalf("%s: err = %v, want ErrEngineNotFound", tc.goos, err)
		}
		for _, w := range append(tc.want, filepath.Join(root, "bin"), "https://github.com/busconductors/bounty-run-desktop/releases", "BOUNTY_ENGINE_DIR") {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q lacks %q", tc.goos, err, w)
			}
		}
		// Without the executable's path there is no layout to show.
		if _, err := resolveEngineBin(noEnv, "", noPath); !errors.Is(err, ErrEngineNotFound) || !strings.Contains(err.Error(), "releases") {
			t.Errorf("%s: no exe: %v", tc.goos, err)
		}
	}
}
