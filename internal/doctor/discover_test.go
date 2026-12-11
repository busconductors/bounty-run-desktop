package doctor

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type fakeToolDirs struct {
	dirs []string
	err  error
}

func (f *fakeToolDirs) ToolDirs() []string { return slices.Clone(f.dirs) }

func (f *fakeToolDirs) AddToolDir(d string) error {
	if f.err != nil {
		return f.err
	}
	f.dirs = append(f.dirs, d)
	return nil
}

// winHost is onWindows with temporary Program Files, LocalAppData and profile
// folders, and a tool-lookup path.
func winHost(t *testing.T) (*windowsHost, *fakeToolDirs, map[string]string) {
	t.Helper()
	env := map[string]string{"ProgramFiles": t.TempDir(), "LOCALAPPDATA": t.TempDir(), "USERPROFILE": t.TempDir()}
	h := onWindows(false)
	h.getenv = func(k string) string { return env[k] }
	dirs := &fakeToolDirs{}
	h.UseToolDirs(dirs)
	return h, dirs, env
}

// put creates an empty file and returns its directory.
func put(t *testing.T, elem ...string) string {
	t.Helper()
	p := filepath.Join(elem...)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(p)
}

func TestWingetInstallAddsOffPathDir(t *testing.T) {
	for _, tc := range []struct {
		tool, root string
		file       []string
	}{
		{"dig", "ProgramFiles", []string{"ISC BIND 9", "bin", "dig.exe"}},
		{"openssl", "ProgramFiles", []string{"OpenSSL-Win64", "bin", "openssl.exe"}},
		{"amass", "LOCALAPPDATA", []string{"Microsoft", "WinGet", "Packages", "OWASP.Amass_Source_x", "amass_windows", "amass.exe"}},
		{"curl", "LOCALAPPDATA", []string{"Microsoft", "WinGet", "Packages", "cURL.cURL_Source_x", "curl-8-mingw", "bin", "curl.exe"}},
		{"curl", "LOCALAPPDATA", []string{"Microsoft", "WinGet", "Links", "curl.exe"}},
	} {
		h, dirs, env := winHost(t)
		var want string
		h.winget = func(string) error {
			want = put(t, append([]string{env[tc.root]}, tc.file...)...)
			return nil
		}
		if _, err := h.Install(tc.tool); err != nil {
			t.Errorf("%s: %v", tc.tool, err)
		}
		if !slices.Equal(dirs.dirs, []string{want}) {
			t.Errorf("%s: tool dirs = %v, want %q", tc.tool, dirs.dirs, want)
		}
	}
}

func TestInstallLeavesPathAloneWhenNotNeeded(t *testing.T) {
	// Already on PATH.
	h, dirs, env := winHost(t)
	put(t, env["ProgramFiles"], "ISC BIND 9", "bin", "dig.exe")
	h.lookPath = func(name string) (string, error) { return name, nil }
	if _, err := h.Install("dig"); err != nil || len(dirs.dirs) != 0 {
		t.Errorf("on PATH: err=%v dirs=%v", err, dirs.dirs)
	}
	// Nothing found where it should be.
	h, dirs, _ = winHost(t)
	if _, err := h.Install("dig"); err != nil || len(dirs.dirs) != 0 {
		t.Errorf("not found: err=%v dirs=%v", err, dirs.dirs)
	}
}

// winget fails for a package that is already installed, which is how an
// off-PATH tool looks to the user.
func TestFailedInstallOfPresentToolIsAdopted(t *testing.T) {
	h, dirs, env := winHost(t)
	want := put(t, env["ProgramFiles"], "ISC BIND 9", "bin", "dig.exe")
	h.winget = func(string) error { return errors.New("already installed") }
	if _, err := h.Install("dig"); err != nil || !slices.Equal(dirs.dirs, []string{want}) {
		t.Fatalf("err=%v dirs=%v", err, dirs.dirs)
	}
	h, _, _ = winHost(t)
	h.winget = func(string) error { return errors.New("no network") }
	if _, err := h.Install("dig"); err == nil {
		t.Fatal("a failed install of an absent tool reported success")
	}
}

func TestToolDirFailureIsReported(t *testing.T) {
	h, dirs, env := winHost(t)
	dirs.err = errors.New("at most 16 directories")
	want := put(t, env["ProgramFiles"], "ISC BIND 9", "bin", "dig.exe")
	_, err := h.Install("dig")
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "16") {
		t.Fatalf("err = %v, want the folder and the reason", err)
	}
}

// The engine's setup reports a go or pipx tool as failed when its folder is not
// on the PATH it inherited.
func TestSetupInstallAddsBinDir(t *testing.T) {
	h, dirs, env := winHost(t)
	gobin := put(t, env["USERPROFILE"], "go", "bin", "subfinder.exe")
	if _, err := h.Install("subfinder"); err != nil || !slices.Equal(dirs.dirs, []string{gobin}) {
		t.Fatalf("go: err=%v dirs=%v", err, dirs.dirs)
	}
	h, dirs, env = winHost(t)
	env["GOPATH"] = t.TempDir()
	put(t, env["GOPATH"], "bin", "subfinder.exe")
	gobin = put(t, env["GOPATH"], "bin", "nuclei.exe")
	if _, err := h.InstallAllCore(); err != nil || !slices.Equal(dirs.dirs, []string{gobin}) {
		t.Fatalf("all core: err=%v dirs=%v", err, dirs.dirs)
	}
}
