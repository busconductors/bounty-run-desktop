// Package services binds the run backend and the engine catalog to the
// frontend as Wails services. The frontend calls them by fully qualified name
// (see frontend/src/lib/bridge/api.js), e.g.
// "github.com/busconductors/bounty-run-desktop/internal/bridge/services.Launch.Preview".
//
// Errors reach the frontend as a RuntimeError whose cause is an ErrorInfo.
package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/busconductors/bounty-run-desktop/internal/catalog"
	"github.com/busconductors/bounty-run-desktop/internal/doctor"
	"github.com/busconductors/bounty-run-desktop/internal/findings"
	"github.com/busconductors/bounty-run-desktop/internal/reports"
	"github.com/busconductors/bounty-run-desktop/internal/runs"
	"github.com/busconductors/bounty-run-desktop/internal/settings"
	"github.com/busconductors/bounty-run-desktop/internal/tracker"
	"github.com/busconductors/bounty-run-desktop/internal/version"
	"github.com/busconductors/bounty-run/core/runstore"
)

// Launch serves the Launch screen.
type Launch struct {
	cat  *catalog.Catalog
	runs *runs.Service
	// For ParsePolicy.
	store *settings.Store
}

// Stages returns the engine's stages in pipeline order.
func (l *Launch) Stages() ([]catalog.Stage, error) { return l.cat.Stages() }

// Modifiers returns the stage modifiers (amass, findomain, nmap-full).
func (l *Launch) Modifiers() ([]catalog.Modifier, error) { return l.cat.Modifiers() }

// Presets returns Quick, Standard and Deep.
func (l *Launch) Presets() []catalog.Preset { return l.cat.Presets() }

// Doctor returns the engine's tool report (cached).
func (l *Launch) Doctor() (catalog.Doctor, error) { return l.cat.Doctor() }

// Version returns the engine version.
func (l *Launch) Version() (catalog.Version, error) { return l.cat.Version() }

// AppVersion returns the desktop app's own version, independent of the engine's.
func (l *Launch) AppVersion() string { return version.Value }

// Preview returns the exact command Start would spawn for r.
func (l *Launch) Preview(r catalog.Request) (catalog.PreviewResult, error) { return l.cat.Preview(r) }

// Start launches r. It resolves r exactly as Preview does.
func (l *Launch) Start(r catalog.Request) (runs.RunRef, error) {
	o, err := l.cat.Resolve(r)
	if err != nil {
		return runs.RunRef{}, err
	}
	return l.runs.StartRun(o)
}

// Doctor serves the Doctor screen.
type Doctor struct {
	svc *doctor.Service
}

// Report returns the toolchain report (cached).
func (d *Doctor) Report() (doctor.Report, error) { return d.svc.Report() }

// Recheck re-runs the toolchain check.
func (d *Doctor) Recheck() (doctor.Report, error) { return d.svc.Recheck() }

// Install installs one tool (or, on Windows, may open its download page), then
// returns a fresh report. On failure the error is returned (the report may still be set).
func (d *Doctor) Install(name string) (doctor.Report, error) { return d.svc.Install(name) }

// InstallAllCore installs every non-optional tool, then returns a fresh report.
func (d *Doctor) InstallAllCore() (doctor.Report, error) { return d.svc.InstallAllCore() }

// Findings serves the Findings view.
type Findings struct {
	svc *findings.Service
	// For the AI actions.
	store   *settings.Store
	runDir  func(dir string) (string, error)
	tracker *tracker.Client
}

// GetFindings returns the findings of the run in dir (a run under the outputs root).
func (f *Findings) GetFindings(dir string) (findings.FindingsResult, error) {
	return f.svc.GetFindings(dir)
}

// ReportInfo says which report files a run has. HTML is summary.html (shown
// in the sandboxed viewer); Markdown lists the files that can be opened
// externally.
type ReportInfo struct {
	HTML     bool     `json:"html"`
	Markdown []string `json:"markdown"`
	PDF      bool     `json:"pdf"`
}

// Reports serves the report viewer's backend.
type Reports struct {
	root   string
	runDir func(dir string) (string, error)
	open   func(path string) error
	engine reports.Engine
	store  *settings.Store
}

// Regenerate rebuilds the report of the run in dir from its saved state,
// picking up or dropping any AI sidecars.
func (r *Reports) Regenerate(dir string) ([]string, error) {
	dir, err := r.runDir(dir)
	if err != nil {
		return nil, err
	}
	return reports.Regenerate(r.engine, dir)
}

// Available returns which report files the run in dir has.
func (r *Reports) Available(dir string) (ReportInfo, error) {
	dir, err := r.runDir(dir)
	if err != nil {
		return ReportInfo{}, err
	}
	info := ReportInfo{Markdown: []string{}}
	_, herr := reports.SafeFile(r.root, dir, reports.HTMLReport, []string{reports.HTMLReport})
	info.HTML = herr == nil
	_, perr := reports.SafeFile(r.root, dir, reports.PDFReport, []string{reports.PDFReport})
	info.PDF = perr == nil
	for _, name := range reports.MarkdownReports {
		if _, err := reports.SafeFile(r.root, dir, name, reports.MarkdownReports); err == nil {
			info.Markdown = append(info.Markdown, name)
		}
	}
	return info, nil
}

// OpenExternal opens FINDINGS.md, SUMMARY.md or report.pdf of the run in dir with the OS
// default handler. The path is validated like the viewer's; the name is
// matched against an allowlist and never reaches a shell.
func (r *Reports) OpenExternal(dir, name string) error {
	dir, err := r.runDir(dir)
	if err != nil {
		return err
	}
	path, err := reports.SafeFile(r.root, dir, name, append(append([]string{}, reports.MarkdownReports...), reports.PDFReport))
	if err != nil {
		return err
	}
	return r.open(path)
}

// renderReportPDF renders the HTML file at htmlPath to a PDF at pdfPath using
// the platform's webview print path (platformRenderPDF). theme is "light" or
// "dark". It is a package variable so tests can swap in a stub and never drive
// a real webview.
var renderReportPDF = platformRenderPDF

// pdfExportMu serializes exports: on Linux each render drives a nested GTK main
// loop on the main thread, so two concurrent ExportPDF calls would stack nested
// loops; on Windows they would share one report.pdf and WebView2 data folder.
// The lock makes the second wait for the first.
var pdfExportMu sync.Mutex

// ExportPDF renders the run's summary.html to report.pdf in the same run dir
// and returns the saved path. theme is "dark" to keep the report's dark
// treatment in print (the renderer sets html[data-pdf-theme="dark"] first);
// "", "light" or any other value render the light print theme.
func (r *Reports) ExportPDF(dir, theme string) (string, error) {
	dir, err := r.runDir(dir)
	if err != nil {
		return "", err
	}
	html, err := reports.SafeFile(r.root, dir, reports.HTMLReport, []string{reports.HTMLReport})
	if err != nil {
		return "", err
	}
	if theme != "dark" {
		theme = "light"
	}
	pdf := filepath.Join(dir, reports.PDFReport)

	pdfExportMu.Lock()
	defer pdfExportMu.Unlock()

	// Drop any stale output first so a failed render can never be mistaken for
	// a fresh one, then confirm the renderer actually produced a PDF.
	if err := os.Remove(pdf); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := renderReportPDF(html, pdf, theme); err != nil {
		return "", err
	}
	if err := verifyPDF(pdf); err != nil {
		return "", err
	}
	return pdf, nil
}

// verifyPDF confirms path exists and begins with the %PDF magic, the safety net
// against a renderer that reports success but writes a blank or error page.
func verifyPDF(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("report PDF missing after render: %w", err)
	}
	defer f.Close()
	var magic [4]byte
	if n, _ := io.ReadFull(f, magic[:]); n < 4 || string(magic[:]) != "%PDF" {
		return errors.New("render produced an invalid report PDF")
	}
	return nil
}

// openWithOS launches the OS default handler for path without a shell.
func openWithOS(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "--", path)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", filepath.Clean(path))
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// Runs exposes run control and streaming.
type Runs struct {
	svc *runs.Service
	// For Explain and the retest letter.
	store  *settings.Store
	doctor func() (doctor.Report, error)
	// For Diff.
	engine reports.Engine
}

// ListRuns returns every run, running ones first.
func (r *Runs) ListRuns() ([]runstore.Run, error) { return r.svc.ListRuns() }

// Attach starts streaming the run in dir.
func (r *Runs) Attach(dir string) (runs.Snapshot, error) { return r.svc.Attach(dir) }

// RunID returns the id in the run's channel names (run:<id>:batch and
// run:<id>:dead), so the frontend can subscribe before it attaches.
func (r *Runs) RunID(dir string) string { return runs.RunID(dir) }

// Detach stops streaming dir; the engine keeps running.
func (r *Runs) Detach(dir string) { r.svc.Detach(dir) }

// Skip asks the engine to skip stage.
func (r *Runs) Skip(dir, stage string) error { return r.svc.Skip(dir, stage) }

// Cancel asks the engine to cancel the run.
func (r *Runs) Cancel(dir string) error { return r.svc.Cancel(dir) }

// HardKill SIGKILLs the run's engine and tools.
func (r *Runs) HardKill(dir string) error { return r.svc.HardKill(dir) }

// EngineLogTail returns the sanitized last n lines of the run's engine.log.
func (r *Runs) EngineLogTail(dir string, n int) string { return r.svc.EngineLogTail(dir, n) }

// diffRuns validates both directories and compares them.
func (r *Runs) diffRuns(dirA, dirB string) (older, newer string, diff runs.DiffResult, err error) {
	if dirA, err = r.svc.RunDir(dirA); err != nil {
		return "", "", diff, err
	}
	if dirB, err = r.svc.RunDir(dirB); err != nil {
		return "", "", diff, err
	}
	older, newer = runs.OrderRuns(dirA, dirB)
	diff, err = runs.Diff(r.engine, older, newer)
	return older, newer, diff, err
}

// Diff compares two runs of one target, given in either order. It is the
// engine's own comparison: no AI, and no consent needed.
func (r *Runs) Diff(dirA, dirB string) (runs.DiffResult, error) {
	_, _, diff, err := r.diffRuns(dirA, dirB)
	return diff, err
}

// ServiceShutdown detaches every run when the app quits. Engines keep running.
func (r *Runs) ServiceShutdown() error {
	r.svc.Close()
	return nil
}

// Settings serves the Settings screen.
type Settings struct {
	store *settings.Store
	// outputsRoot is the read-only outputs root; open launches the OS handler.
	outputsRoot string
	open        func(path string) error
	// onToolDirsChanged runs after a Save or Reset that changed the tool dirs.
	onToolDirsChanged func()
	// window reports the OS theme and paints the native window; may be nil.
	window WindowTheme
}

// WindowTheme is the native-window side of the theme setting. The shell
// implements it.
type WindowTheme interface {
	SystemDark() bool
	SetWindowTheme(resolved string) error
}

// SettingsInfo is the read-only facts the Tools panel shows.
type SettingsInfo struct {
	ConfigPath        string   `json:"configPath"`
	EngineBin         string   `json:"engineBin"`
	EngineError       string   `json:"engineError"`
	AppVersion        string   `json:"appVersion"`
	SuggestedToolDirs []string `json:"suggestedToolDirs"`
	OutputsRoot       string   `json:"outputsRoot"`
}

// Info returns where the settings live, which engine is used (or why none
// is), the app version and tool directories worth suggesting.
func (s *Settings) Info() SettingsInfo {
	info := SettingsInfo{ConfigPath: s.store.Path(), AppVersion: version.Value, OutputsRoot: s.outputsRoot}
	if bin, err := runs.EngineBin(); err != nil {
		info.EngineError = err.Error()
	} else {
		info.EngineBin = bin
	}
	home, _ := os.UserHomeDir()
	info.SuggestedToolDirs = settings.SuggestedToolDirs(os.Getenv, home, s.store.ToolDirs())
	return info
}

// OpenOutputs opens the outputs root in the OS file manager. The path is the
// stored root; nothing from the caller is used.
func (s *Settings) OpenOutputs() error {
	if s.open == nil || s.outputsRoot == "" {
		return errors.New("outputs folder unavailable")
	}
	return s.open(s.outputsRoot)
}

// ClearRefreshIPIntel turns the one-shot "refresh IP-intel on next run" off.
func (s *Settings) ClearRefreshIPIntel() error { return s.store.SetRefreshIPIntel(false) }

// SystemDark reports whether the OS prefers a dark theme. Without a window it
// reports dark, the app's home theme.
func (s *Settings) SystemDark() bool {
	if s.window == nil {
		return true
	}
	return s.window.SystemDark()
}

// SetWindowTheme sets the native window background for a resolved theme
// ("dark" or "light"). Anything else is an error.
func (s *Settings) SetWindowTheme(resolved string) error {
	if resolved != "dark" && resolved != "light" {
		return fmt.Errorf("window theme must be \"dark\" or \"light\", got %q", resolved)
	}
	if s.window == nil {
		return nil
	}
	return s.window.SetWindowTheme(resolved)
}

// notifyIfToolDirsChanged fires the callback when the tool dirs differ from before.
func (s *Settings) notifyIfToolDirsChanged(before []string) {
	if s.onToolDirsChanged != nil && !slices.Equal(before, s.store.ToolDirs()) {
		s.onToolDirsChanged()
	}
}

// Get returns the current settings.
func (s *Settings) Get() settings.Settings { return s.store.Get() }

// Defaults returns the built-in defaults, for "restore defaults" previews.
func (s *Settings) Defaults() settings.Settings { return settings.Defaults() }

// Save validates and persists a settings.Settings document, returning the
// normalized value. Invalid fields come back as a "validation" ErrorInfo with
// Fields set. It takes the raw payload so that one carrying a credential field
// is rejected rather than silently trimmed.
func (s *Settings) Save(raw json.RawMessage) (settings.Settings, error) {
	before := s.store.ToolDirs()
	out, err := s.store.SaveJSON(raw)
	if err == nil {
		s.notifyIfToolDirsChanged(before)
	}
	return out, err
}

// Reset restores and persists the defaults.
func (s *Settings) Reset() (settings.Settings, error) {
	before := s.store.ToolDirs()
	out, err := s.store.Reset()
	if err == nil {
		s.notifyIfToolDirsChanged(before)
	}
	return out, err
}

// ErrorInfo is the cause the frontend receives with a failed call. Kind is
// "launch" (the engine never started; Tail is its sanitized engine.log tail
// and Dir the kept run dir), "cap" (too many active runs), "validation"
// (Fields maps JSON paths such as "launch.Proxy" to messages) or "error".
type ErrorInfo struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Tail    string `json:"tail,omitempty"`
	Dir     string `json:"dir,omitempty"`

	Fields map[string]string `json:"fields,omitempty"`
}

func errorInfo(err error) ErrorInfo {
	var le *runs.LaunchError
	var ve *settings.ValidationError
	switch {
	case errors.As(err, &ve):
		return ErrorInfo{Kind: "validation", Message: ve.Error(), Fields: ve.Fields}
	case errors.As(err, &le):
		msg := "engine exited before starting"
		if le.Outcome != "" {
			msg = "engine did not start in time — " + le.Outcome
		}
		return ErrorInfo{Kind: "launch", Message: msg, Tail: le.Tail, Dir: le.Dir}
	case errors.Is(err, runs.ErrCapReached):
		return ErrorInfo{Kind: "cap", Message: err.Error()}
	default:
		return ErrorInfo{Kind: "error", Message: err.Error()}
	}
}

func marshalError(err error) []byte {
	b, jerr := json.Marshal(errorInfo(err))
	if jerr != nil {
		return nil
	}
	return b
}

// Bind returns the services to register with the application. window may be nil.
func Bind(svc *runs.Service, cat *catalog.Catalog, store *settings.Store, window WindowTheme) []application.Service {
	opts := application.ServiceOptions{MarshalError: marshalError}
	tools := doctor.New(cat)
	tools.UseToolDirs(store)
	track := tracker.New(cat.Engine)
	return []application.Service{
		application.NewServiceWithOptions(&Launch{cat: cat, runs: svc, store: store}, opts),
		application.NewServiceWithOptions(&AI{store: store, runDir: svc.RunDir}, opts),
		application.NewServiceWithOptions(&Runs{svc: svc, store: store, doctor: tools.Report, engine: cat.Engine}, opts),
		application.NewServiceWithOptions(&Findings{svc: findings.New(svc.RunDir), store: store, runDir: svc.RunDir, tracker: track}, opts),
		application.NewServiceWithOptions(&Tracker{runDir: svc.RunDir, tracker: track}, opts),
		application.NewServiceWithOptions(&Reports{root: svc.Root(), runDir: svc.RunDir, open: openWithOS, engine: cat.Engine, store: store}, opts),
		application.NewServiceWithOptions(&Doctor{svc: tools}, opts),
		application.NewServiceWithOptions(&Settings{store: store, window: window, outputsRoot: svc.Root(), open: openWithOS, onToolDirsChanged: func() {
			// Drop the stale report now, then re-check off the call path.
			cat.InvalidateDoctor()
			go func() { _, _ = cat.RecheckDoctor() }()
		}}, opts),
	}
}
