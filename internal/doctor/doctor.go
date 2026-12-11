// Package doctor shapes the engine's tool report for the Doctor screen: one
// row per tool with its status, version, path, install guidance and the
// stages or modifiers that depend on it. The report itself (and its caching
// and single-flight) comes from the catalog.
package doctor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/busconductors/bounty-run-desktop/internal/catalog"
)

// Row statuses.
const (
	StatusOK      = "ok"
	StatusMissing = "missing"
	StatusError   = "error"
	// StatusNeedsPath: installed, but in a directory that is not on PATH.
	StatusNeedsPath = "needs_path"
	// StatusUnavailable: not installed, and there is no way to on this system.
	StatusUnavailable = "unavailable"
)

// Row is one tool.
type Row struct {
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Version  string   `json:"version"`
	Path     string   `json:"path"`
	Optional bool     `json:"optional"`
	Guidance string   `json:"guidance"`
	Affects  []string `json:"affects"`
	// Action is "", ActionDownload, ActionInstallGo or ActionNone.
	Action string `json:"action,omitempty"`
}

// Report is the Doctor screen's data. Missing counts the not-ready rows (missing or needs_path),
// not the unavailable ones.
type Report struct {
	Rows    []Row `json:"rows"`
	Missing int   `json:"missing"`
}

// Source supplies the engine's tool report; *catalog.Catalog is one.
type Source interface {
	Doctor() (catalog.Doctor, error)
	RecheckDoctor() (catalog.Doctor, error)
	Setup(args []string) error
}

// Service serves the Doctor screen.
type Service struct {
	src Source
	// goos picks the install methods; the rest are the host calls Windows uses.
	goos     string
	dirs     ToolDirs // nil: installs record no folders
	getenv   func(string) string
	lookPath func(string) (string, error)
	winget   func(id string) error
	open     func(url string) error
}

// New returns a Service reading from src.
func New(src Source) *Service {
	return &Service{src: src, goos: runtime.GOOS, lookPath: exec.LookPath, winget: runWinget, open: openURL, getenv: os.Getenv}
}

// Report returns the (cached) tool report.
func (s *Service) Report() (Report, error) { return s.shape(s.src.Doctor()) }

// Recheck re-runs the tool check and returns its report.
func (s *Service) Recheck() (Report, error) { return s.shape(s.src.RecheckDoctor()) }

// Install installs one tool, then re-checks. It uses the engine's setup, except
// on Windows for tools the engine would install with apt (see windows.go).
func (s *Service) Install(name string) (Report, error) {
	if name == "" || strings.HasPrefix(name, "-") {
		return Report{}, fmt.Errorf("invalid tool name %q", name)
	}
	if s.goos == "windows" {
		return s.installWindows(name)
	}
	return s.setup(name)
}

// InstallAllCore installs every non-optional tool, then re-checks.
func (s *Service) InstallAllCore() (Report, error) {
	if s.goos == "windows" {
		return s.installAllCoreWindows()
	}
	return s.setup("--all-core")
}

// setup runs `setup --yes arg`; a failed install still returns the fresh
// report next to the error so the screen reflects what did get installed.
func (s *Service) setup(arg string) (Report, error) {
	return s.recheckAfter(s.src.Setup([]string{"--yes", arg}))
}

// recheckAfter returns the fresh report, with the install's error first.
func (s *Service) recheckAfter(installErr error) (Report, error) {
	rep, err := s.Recheck()
	if installErr != nil {
		return rep, installErr
	}
	return rep, err
}

func (s *Service) shape(d catalog.Doctor, err error) (Report, error) {
	if err != nil {
		return Report{}, err
	}
	rep := Report{Rows: make([]Row, 0, len(d.Tools))}
	for _, t := range d.Tools {
		r := Row{
			Name: t.Name, Version: t.Version, Path: t.Path, Optional: t.Optional,
			Status:   status(t.Status),
			Guidance: t.InstallHint,
			Affects:  append([]string{}, t.RequiredBy...),
		}
		// A modifier named after its tool (amass) is affected too.
		if slices.Contains(d.MissingByStage[t.Name], t.Name) && !slices.Contains(r.Affects, t.Name) {
			r.Affects = append(r.Affects, t.Name)
		}
		if s.goos == "windows" && r.Status == StatusMissing && windowsUnavailable[t.Name] {
			r.Status = StatusUnavailable
			r.Action = ActionNone
			r.Guidance = "Not available on Windows; stages that use " + t.Name + " are limited"
		}
		if r.Status == StatusNeedsPath {
			rep.Missing++
			dir := ""
			if t.Path != "" {
				dir = filepath.Dir(t.Path)
			}
			r.Guidance = "Installed at " + dir + " — add it to PATH"
		} else if r.Status == StatusMissing {
			rep.Missing++
			if r.Guidance == "" {
				r.Guidance = "Install " + t.Name + " and make sure it is on PATH."
			}
		}
		if s.goos == "windows" && (r.Status == StatusMissing || r.Status == StatusError) {
			s.windowsRow(&r)
		}
		rep.Rows = append(rep.Rows, r)
	}
	return rep, nil
}

// status maps the engine's status; unknown_version still means installed.
func status(s string) string {
	switch s {
	case "ok", "unknown_version":
		return StatusOK
	case "missing":
		return StatusMissing
	case "installed_needs_path":
		return StatusNeedsPath
	}
	return StatusError
}
