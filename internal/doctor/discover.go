package doctor

// Finding where a Windows install landed. The app's PATH is the one it was
// started with, and some packages never add themselves to it, so the folder is
// added to the app's own tool directories.

import (
	"fmt"
	"os"
	"path/filepath"
)

// ToolDirs is the app's tool-lookup path, prepended to PATH for scans and tool
// checks; *settings.Store is one.
type ToolDirs interface {
	ToolDirs() []string
	AddToolDir(dir string) error
}

// UseToolDirs makes installs record the folders they land in.
func (s *Service) UseToolDirs(d ToolDirs) { s.dirs = d }

// wingetFixedDirs are the folders, under Program Files, of the packages that
// install there. Portable packages are found under winget's own folders.
var wingetFixedDirs = map[string][]string{
	"GoLang.Go":                  {"Go", "bin"},
	"ISC.Bind":                   {"ISC BIND 9", "bin"},
	"ShiningLight.OpenSSL.Light": {"OpenSSL-Win64", "bin"},
}

// under joins elem to the folder named by the environment variable, or returns
// "" when the variable does not hold an absolute path.
func (s *Service) under(env string, elem ...string) string {
	root := s.getenv(env)
	if !filepath.IsAbs(root) {
		return ""
	}
	return filepath.Join(append([]string{root}, elem...)...)
}

// installPatterns are glob patterns for the folders m can install into.
func (s *Service) installPatterns(m windowsMethod) []string {
	var out []string
	add := func(env string, elem ...string) {
		if p := s.under(env, elem...); p != "" {
			out = append(out, p)
		}
	}
	switch {
	case m.goPkg:
		// Where `go install` writes: $GOBIN, else the first $GOPATH, else ~\go.
		if gobin := s.getenv("GOBIN"); filepath.IsAbs(gobin) {
			return []string{gobin}
		}
		if list := filepath.SplitList(s.getenv("GOPATH")); len(list) > 0 && filepath.IsAbs(list[0]) {
			return []string{filepath.Join(list[0], "bin")}
		}
		add("USERPROFILE", "go", "bin")
	case m.pipx:
		add("USERPROFILE", ".local", "bin")
	case m.winget != "":
		if fixed := wingetFixedDirs[m.winget]; fixed != nil {
			add("ProgramFiles", fixed...)
		}
		for _, base := range [][]string{{"LOCALAPPDATA", "Microsoft", "WinGet"}, {"ProgramFiles", "WinGet"}} {
			add(base[0], append(base[1:len(base):len(base)], "Links")...)
			pkg := append(base[1:len(base):len(base)], "Packages", m.winget+"_*")
			add(base[0], pkg...)
			add(base[0], append(pkg, "*")...)
			add(base[0], append(pkg, "*", "bin")...)
		}
	}
	return out
}

// findExe returns the first folder matching patterns that holds the file exe.
func findExe(exe string, patterns []string) string {
	for _, p := range patterns {
		matches, _ := filepath.Glob(p) // the only error is a bad pattern
		for _, dir := range matches {
			if isFile(filepath.Join(dir, exe)) {
				return dir
			}
		}
	}
	return ""
}

func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// finishInstall records where name landed and returns the install's error. A
// tool that is there off PATH counts as installed even if the installer
// failed: winget does for a package that is already installed.
func (s *Service) finishInstall(name string, m windowsMethod, installErr error) error {
	if s.dirs == nil {
		return installErr
	}
	if _, err := s.lookPath(name); err == nil {
		return installErr
	}
	dir := findExe(name+".exe", s.installPatterns(m))
	if dir == "" {
		return installErr
	}
	return s.addToolDir(dir)
}

func (s *Service) addToolDir(dir string) error {
	for _, d := range s.dirs.ToolDirs() {
		if d == dir {
			return nil
		}
	}
	if err := s.dirs.AddToolDir(dir); err != nil {
		return fmt.Errorf("installed in %s, but that folder could not be added to the tool directories (add it in Settings → Tools): %w", dir, err)
	}
	return nil
}
