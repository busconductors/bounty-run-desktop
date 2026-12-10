package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/catalog"
	"github.com/busconductors/bounty-run-desktop/internal/runs"
	"github.com/busconductors/bounty-run-desktop/internal/settings"
	"github.com/busconductors/bounty-run/core/engine"
)

// TestFrontendCallsExist checks that every bound method the frontend calls by
// name exists, so a rename on either side fails here and not at run time.
func TestFrontendCallsExist(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "lib", "bridge", "api.js"))
	if err != nil {
		t.Fatal(err)
	}
	pkg := regexp.MustCompile(`const PKG = '([^']+)'`).FindSubmatch(src)
	if pkg == nil || string(pkg[1]) != reflect.TypeFor[Launch]().PkgPath() {
		t.Fatalf("api.js PKG = %q, want %q", pkg, reflect.TypeFor[Launch]().PkgPath())
	}
	types := map[string]reflect.Type{"Launch": reflect.TypeFor[*Launch](), "Runs": reflect.TypeFor[*Runs](), "Doctor": reflect.TypeFor[*Doctor](), "Findings": reflect.TypeFor[*Findings](), "Reports": reflect.TypeFor[*Reports](), "Settings": reflect.TypeFor[*Settings](), "AI": reflect.TypeFor[*AI](), "Tracker": reflect.TypeFor[*Tracker]()}
	calls := regexp.MustCompile(`call\('(\w+)\.(\w+)'`).FindAllSubmatch(src, -1)
	if len(calls) < 10 {
		t.Fatalf("found only %d calls in api.js", len(calls))
	}
	for _, c := range calls {
		typ, ok := types[string(c[1])]
		if !ok {
			t.Errorf("api.js calls unknown service %s", c[1])
			continue
		}
		if _, ok := typ.MethodByName(string(c[2])); !ok {
			t.Errorf("api.js calls %s.%s, which is not bound", c[1], c[2])
		}
	}
}

// TestRunsBindsNoLifecycleMethods keeps Close and friends off the frontend.
func TestRunsBindsNoLifecycleMethods(t *testing.T) {
	var names []string
	typ := reflect.TypeFor[*Runs]()
	for i := range typ.NumMethod() {
		names = append(names, typ.Method(i).Name)
	}
	want := []string{"Attach", "Cancel", "Detach", "Diff", "DraftRetest", "EngineLogTail", "Explain", "HardKill", "ListRuns", "RunID", "ServiceShutdown", "Skip"}
	if !slices.Equal(names, want) {
		t.Fatalf("Runs methods = %v, want %v", names, want)
	}
}

// TestRunIDNamesTheBatchChannel: the frontend subscribes to run:<id>:batch
// before it attaches, so it needs the id Attach will emit on.
func TestRunIDNamesTheBatchChannel(t *testing.T) {
	r := &Runs{}
	for _, dir := range []string{"/o/a.com/20250101-000000", "/o/a.com/20250101-000000/", "/o/./a.com/x"} {
		if got, want := r.RunID(dir), runs.RunID(dir); got != want {
			t.Errorf("RunID(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestMarshalErrorKinds(t *testing.T) {
	cases := []struct {
		err  error
		want ErrorInfo
	}{
		{&runs.LaunchError{Dir: "/o/a.com/1", Tail: "usage: bad flag", Err: engine.ErrExited},
			ErrorInfo{Kind: "launch", Message: "engine exited before starting", Tail: "usage: bad flag", Dir: "/o/a.com/1"}},
		{fmt.Errorf("start: %w", &runs.LaunchError{Tail: "t", Outcome: "stopped", Err: engine.ErrNoStart}),
			ErrorInfo{Kind: "launch", Message: "engine did not start in time — stopped", Tail: "t"}},
		{runs.ErrCapReached, ErrorInfo{Kind: "cap", Message: runs.ErrCapReached.Error()}},
		{fmt.Errorf("save: %w", &settings.ValidationError{Fields: map[string]string{"launch.Proxy": "bad"}}),
			ErrorInfo{Kind: "validation", Message: "invalid settings: launch.Proxy: bad", Fields: map[string]string{"launch.Proxy": "bad"}}},
		{errors.New("invalid target"), ErrorInfo{Kind: "error", Message: "invalid target"}},
	}
	for _, c := range cases {
		var got ErrorInfo
		if err := json.Unmarshal(marshalError(c.err), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("marshalError(%v) = %+v, want %+v", c.err, got, c.want)
		}
	}
}

func TestStartRejectsWhatPreviewRejects(t *testing.T) {
	root := t.TempDir()
	svc, err := runs.New(runs.Config{Root: root, EngineBin: "/nonexistent", Emitter: nop{}})
	if err != nil {
		t.Fatal(err)
	}
	stages := `{"schema":1,"stages":[{"id":"subs","num":1,"title":"S","tier":"passive"}]}`
	cat := catalog.New(catalog.Config{Root: root, EngineBin: "/nonexistent", Exec: func(string, ...string) ([]byte, error) {
		return []byte(stages), nil
	}})
	l := &Launch{cat: cat, runs: svc}
	r := catalog.Request{Options: engine.Options{Target: "example.com"}, Stages: []string{"warp"}}
	if _, err := l.Start(r); err == nil {
		t.Fatal("Start accepted an unknown stage")
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Fatalf("rejected start left %d entries", len(entries))
	}
}

type nop struct{}

func (nop) Emit(string, any) {}

func TestReportsOpenExternalValidates(t *testing.T) {
	root := t.TempDir()
	run := filepath.Join(root, "ex.com", "20250101-000000")
	if err := os.MkdirAll(run, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"FINDINGS.md", "findings.json", "summary.html"} {
		if err := os.WriteFile(filepath.Join(run, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var opened []string
	r := &Reports{root: root, open: func(p string) error { opened = append(opened, p); return nil },
		runDir: func(d string) (string, error) {
			if filepath.Dir(filepath.Dir(d)) != root {
				return "", errors.New("not a run dir")
			}
			return d, nil
		}}
	if err := r.OpenExternal(run, "FINDINGS.md"); err != nil || len(opened) != 1 {
		t.Fatalf("err %v opened %v", err, opened)
	}
	for _, name := range []string{"findings.json", "summary.html", "../FINDINGS.md", "/etc/passwd"} {
		if err := r.OpenExternal(run, name); err == nil {
			t.Errorf("%s opened", name)
		}
	}
	// SUMMARY.md is allowlisted: refused only while the file is missing.
	if err := r.OpenExternal(run, "SUMMARY.md"); err == nil {
		t.Error("missing SUMMARY.md opened")
	}
	if err := os.WriteFile(filepath.Join(run, "SUMMARY.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.OpenExternal(run, "SUMMARY.md"); err != nil {
		t.Errorf("present SUMMARY.md: %v", err)
	}
	opened = opened[:1]
	if err := r.OpenExternal(t.TempDir(), "FINDINGS.md"); err == nil {
		t.Error("foreign dir opened")
	}
	if len(opened) != 1 {
		t.Errorf("opened %v", opened)
	}
	info, err := r.Available(run)
	if err != nil || !info.HTML || !slices.Equal(info.Markdown, []string{"FINDINGS.md", "SUMMARY.md"}) {
		t.Errorf("available %+v %v", info, err)
	}
}

func pdfReports(t *testing.T) (*Reports, string, *[]string) {
	t.Helper()
	root := t.TempDir()
	run := filepath.Join(root, "ex.com", "20250101-000000")
	if err := os.MkdirAll(run, 0o700); err != nil {
		t.Fatal(err)
	}
	opened := &[]string{}
	r := &Reports{root: root, open: func(p string) error { *opened = append(*opened, p); return nil },
		runDir: func(d string) (string, error) { return d, nil }}
	return r, run, opened
}

func TestAvailableReportsPDF(t *testing.T) {
	r, run, _ := pdfReports(t)
	info, err := r.Available(run)
	if err != nil || info.PDF {
		t.Fatalf("absent: %+v %v", info, err)
	}
	if err := os.WriteFile(filepath.Join(run, "report.pdf"), []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err = r.Available(run)
	if err != nil || !info.PDF {
		t.Fatalf("present: %+v %v", info, err)
	}
}

func TestExportPDFValidatesRunDirAndTarget(t *testing.T) {
	r, run, _ := pdfReports(t)
	var calls []string
	orig := renderReportPDF
	t.Cleanup(func() { renderReportPDF = orig })
	renderReportPDF = func(htmlPath, pdfPath, theme string) error {
		calls = append(calls, pdfPath)
		return os.WriteFile(pdfPath, []byte("%PDF-stub"), 0o600)
	}

	// (a) no summary.html: an error, the renderer is never called, no report.pdf.
	if _, err := r.ExportPDF(run, "light"); err == nil {
		t.Error("export without summary.html succeeded")
	}
	if len(calls) != 0 {
		t.Errorf("renderer ran without summary.html: %v", calls)
	}
	if _, err := os.Stat(filepath.Join(run, "report.pdf")); err == nil {
		t.Error("report.pdf written without summary.html")
	}

	// (b) with summary.html: returns <runDir>/report.pdf and the stub produced it.
	if err := os.WriteFile(filepath.Join(run, "summary.html"), []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := r.ExportPDF(run, "dark")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	want := filepath.Join(run, "report.pdf")
	if got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	if len(calls) != 1 || calls[0] != want {
		t.Errorf("renderer calls = %v, want [%q]", calls, want)
	}
	if b, err := os.ReadFile(want); err != nil || string(b) != "%PDF-stub" {
		t.Errorf("report.pdf = %q (%v), want stub output", b, err)
	}

	// (c) a renderer that reports success but writes a non-PDF is rejected, and
	// the stale report.pdf from (b) is removed first so it cannot linger.
	renderReportPDF = func(htmlPath, pdfPath, theme string) error {
		return os.WriteFile(pdfPath, []byte("<html>error</html>"), 0o600)
	}
	if _, err := r.ExportPDF(run, "light"); err == nil {
		t.Error("export accepted a non-PDF render result")
	}
}

func TestOpenExternalAllowsPDFRejectsOther(t *testing.T) {
	r, run, opened := pdfReports(t)
	for _, n := range []string{"report.pdf", "findings.json"} {
		if err := os.WriteFile(filepath.Join(run, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.OpenExternal(run, "report.pdf"); err != nil || len(*opened) != 1 {
		t.Fatalf("err %v opened %v", err, *opened)
	}
	if err := r.OpenExternal(run, "findings.json"); err == nil {
		t.Error("findings.json opened")
	}
}

func TestSettingsServiceSaveGet(t *testing.T) {
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := &Settings{store: store}
	if got := svc.Get(); got.Launch.Intensity != "intrusive" {
		t.Fatalf("Get = %+v", got)
	}
	if !reflect.DeepEqual(svc.Defaults(), settings.Defaults()) {
		t.Error("Defaults differ")
	}
	s := svc.Get()
	s.Launch.Threads = 6
	saved, err := svc.Save(payload(t, s))
	if err != nil || saved.Launch.Threads != 6 || svc.Get().Launch.Threads != 6 {
		t.Fatalf("Save = %+v, %v", saved, err)
	}

	s.Launch.Proxy = "http://u:p@127.0.0.1:1"
	_, err = svc.Save(payload(t, s))
	var info ErrorInfo
	if jerr := json.Unmarshal(marshalError(err), &info); jerr != nil {
		t.Fatal(jerr)
	}
	if info.Kind != "validation" || info.Fields["launch.Proxy"] == "" {
		t.Fatalf("info = %+v", info)
	}
	if svc.Get().Launch.Proxy != "" {
		t.Error("rejected save changed state")
	}
	if r, err := svc.Reset(); err != nil || r.Launch.Threads != 0 {
		t.Fatalf("Reset = %+v, %v", r, err)
	}
}

func TestSettingsToolDirsCallbackAndInfo(t *testing.T) {
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	svc := &Settings{store: store, onToolDirsChanged: func() { calls++ }}
	s := svc.Get()
	s.Launch.Threads = 3
	if _, err := svc.Save(payload(t, s)); err != nil || calls != 0 {
		t.Fatalf("unchanged dirs: calls %d err %v", calls, err)
	}
	s.Paths.ToolDirs = []string{t.TempDir()}
	if _, err := svc.Save(payload(t, s)); err != nil || calls != 1 {
		t.Fatalf("changed dirs: calls %d err %v", calls, err)
	}
	if _, err := svc.Save(payload(t, s)); err != nil || calls != 1 {
		t.Fatalf("same dirs again: calls %d err %v", calls, err)
	}
	s.Paths.ToolDirs = []string{"relative"}
	if _, err := svc.Save(payload(t, s)); err == nil || calls != 1 {
		t.Fatalf("invalid save: calls %d err %v", calls, err)
	}
	if _, err := svc.Reset(); err != nil || calls != 2 {
		t.Fatalf("reset: calls %d err %v", calls, err)
	}
	info := svc.Info()
	if info.ConfigPath != store.Path() || info.SuggestedToolDirs == nil {
		t.Fatalf("info = %+v", info)
	}
	if info.EngineBin == "" && info.EngineError == "" {
		t.Error("neither engine nor error")
	}
}

func TestSettingsOpenOutputsAndClearRefresh(t *testing.T) {
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var opened []string
	svc := &Settings{store: store, outputsRoot: "/out/root", open: func(p string) error { opened = append(opened, p); return nil }}
	if err := svc.OpenOutputs(); err != nil || !reflect.DeepEqual(opened, []string{"/out/root"}) {
		t.Fatalf("opened %v err %v", opened, err)
	}
	if svc.Info().OutputsRoot != "/out/root" {
		t.Errorf("info = %+v", svc.Info())
	}
	if err := (&Settings{store: store}).OpenOutputs(); err == nil {
		t.Error("open without root succeeded")
	}
	s := svc.Get()
	s.Data.RefreshIPIntelNextRun = true
	if _, err := svc.Save(payload(t, s)); err != nil || !svc.Get().Data.RefreshIPIntelNextRun {
		t.Fatalf("save: %v", err)
	}
	if err := svc.ClearRefreshIPIntel(); err != nil || svc.Get().Data.RefreshIPIntelNextRun {
		t.Fatalf("clear: %v", err)
	}
	reopened, err := settings.Open(store.Path())
	if err != nil || reopened.Get().Data.RefreshIPIntelNextRun {
		t.Fatalf("not persisted: %v", err)
	}
}

type fakeWindow struct {
	dark bool
	set  []string
	err  error
}

func (f *fakeWindow) SystemDark() bool { return f.dark }
func (f *fakeWindow) SetWindowTheme(r string) error {
	f.set = append(f.set, r)
	return f.err
}

func TestSettingsWindowTheme(t *testing.T) {
	w := &fakeWindow{dark: false}
	svc := &Settings{window: w}
	if svc.SystemDark() {
		t.Error("SystemDark ignored the window")
	}
	w.dark = true
	if !svc.SystemDark() {
		t.Error("SystemDark ignored the window")
	}
	for _, ok := range []string{"dark", "light"} {
		if err := svc.SetWindowTheme(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	if !reflect.DeepEqual(w.set, []string{"dark", "light"}) {
		t.Errorf("set = %v", w.set)
	}
	for _, bad := range []string{"", "system", "Dark", "blue"} {
		if err := svc.SetWindowTheme(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if len(w.set) != 2 {
		t.Errorf("invalid values reached the window: %v", w.set)
	}
	w.err = errors.New("boom")
	if err := svc.SetWindowTheme("dark"); err == nil {
		t.Error("window error swallowed")
	}
}

func TestSettingsWindowThemeNilSafe(t *testing.T) {
	svc := &Settings{}
	if !svc.SystemDark() {
		t.Error("nil window should report dark")
	}
	if err := svc.SetWindowTheme("light"); err != nil {
		t.Errorf("valid value with nil window: %v", err)
	}
	if err := svc.SetWindowTheme("neon"); err == nil {
		t.Error("invalid value accepted with nil window")
	}
}

// payload is the JSON the frontend would send for s.
func payload(t *testing.T, s settings.Settings) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSettingsSaveRejectsKeyFields(t *testing.T) {
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := &Settings{store: store}
	if _, err := svc.Save(json.RawMessage(`{"ai":{"apiKey":"sk-leak"}}`)); err == nil {
		t.Fatal("a key field was accepted")
	}
}

func TestReportsRegenerate(t *testing.T) {
	var got []string
	r := &Reports{
		runDir: func(dir string) (string, error) {
			if dir != "ok" {
				return "", errors.New("not a run directory")
			}
			return "/abs/run", nil
		},
		engine: func(args ...string) ([]byte, error) {
			got = args
			return []byte(`{"ok":true,"outputs":["/abs/run/summary.html"]}`), nil
		},
	}
	if _, err := r.Regenerate("/etc"); err == nil || got != nil {
		t.Fatalf("outside dir reached the engine: %v %q", err, got)
	}
	out, err := r.Regenerate("ok")
	if err != nil || len(out) != 1 || len(got) != 3 || got[1] != "/abs/run" {
		t.Fatalf("regenerate: %q %v (args %q)", out, err, got)
	}
}
