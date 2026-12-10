package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cfg", "settings.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return st, path
}

func intp(n int) *int { return &n }

func TestDefaults(t *testing.T) {
	d := Defaults()
	if d.Schema != 1 || d.Launch.Preset != "standard" || d.Launch.Intensity != "intrusive" ||
		d.App.Density != "comfortable" || d.App.PDFTheme != "light" || d.App.Theme != "dark" || d.Paths.ToolDirs == nil {
		t.Fatalf("defaults = %+v", d)
	}
	if _, err := Validate(d); err != nil {
		t.Fatalf("defaults invalid: %v", err)
	}
}

func TestMissingFileIsDefaults(t *testing.T) {
	st, path := newStore(t)
	if !reflect.DeepEqual(st.Get(), Defaults()) {
		t.Fatalf("got %+v", st.Get())
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("Open created the file")
	}
	if st.Path() != path {
		t.Fatalf("Path = %q", st.Path())
	}
}

func TestRoundTripPermsAndNoHeaders(t *testing.T) {
	st, path := newStore(t)
	tool := t.TempDir()
	s := Defaults()
	s.Launch = Launch{
		Preset: "Deep", Intensity: "active", Proxy: " http://127.0.0.1:8080 ", UserAgent: "ua", RateLimit: 2.5,
		Threads: 4, Timeout: 30, Wordlist: "/tmp/w.txt", Resolvers: "/tmp/r.txt", DNSRate: 10, MaxHosts: 5,
		NucleiSeverity: "High, low,HIGH", NucleiC: 3, NucleiTimeout: 9, MaxParamURLs: 7, Retries: intp(2),
		EvidenceMaxBody: 100, NoTrack: true, PreparedBy: "me", Team: "t",
	}
	s.App = App{Density: "compact", PDFTheme: "dark", Theme: "light"}
	s.Paths.ToolDirs = []string{tool, tool + "/"}
	s.Data.RefreshIPIntelNextRun = true
	got, err := st.Save(s)
	if err != nil {
		t.Fatal(err)
	}
	if got.Launch.Preset != "deep" || got.Launch.NucleiSeverity != "low,high" || got.Launch.Proxy != "http://127.0.0.1:8080" {
		t.Errorf("not normalized: %+v", got.Launch)
	}
	if !reflect.DeepEqual(got.Paths.ToolDirs, []string{tool}) {
		t.Errorf("toolDirs = %v", got.Paths.ToolDirs)
	}
	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(st2.Get(), got) {
		t.Errorf("reload = %+v, want %+v", st2.Get(), got)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(path))
	if di.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v", di.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	if _, ok := top["headers"]; ok {
		t.Error("top-level headers key")
	}
	var launch map[string]any
	if err := json.Unmarshal(top["launch"], &launch); err != nil {
		t.Fatal(err)
	}
	for k := range launch {
		if strings.EqualFold(k, "headers") {
			t.Errorf("launch has a %s key", k)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("leftover temp files: %v", entries)
	}
}

func TestToolDirsMarshalAsEmptyArray(t *testing.T) {
	st, path := newStore(t)
	s := Defaults()
	s.Paths.ToolDirs = nil
	if _, err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"toolDirs": []`) {
		t.Errorf("toolDirs not []: %s", raw)
	}
	var back Settings
	_ = json.Unmarshal(raw, &back)
	if st.ToolDirs() == nil {
		t.Error("ToolDirs nil")
	}
}

func TestEmptyEnumsNormalizeToDefaults(t *testing.T) {
	got, err := Validate(Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Launch.Preset != "standard" || got.Launch.Intensity != "intrusive" || got.App.Density != "comfortable" || got.App.PDFTheme != "light" || got.App.Theme != "dark" || got.Schema != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestValidationTable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	_ = os.WriteFile(file, nil, 0o600)
	good := t.TempDir()
	many := make([]string, 17)
	for i := range many {
		many[i] = good
	}
	cases := []struct {
		name string
		mod  func(*Settings)
		key  string
	}{
		{"proxy userinfo", func(s *Settings) { s.Launch.Proxy = "http://u:p@127.0.0.1:8080" }, "launch.Proxy"},
		{"proxy user only", func(s *Settings) { s.Launch.Proxy = "http://u@127.0.0.1:8080" }, "launch.Proxy"},
		{"proxy bad scheme", func(s *Settings) { s.Launch.Proxy = "ftp://h:1" }, "launch.Proxy"},
		{"proxy no port", func(s *Settings) { s.Launch.Proxy = "http://host" }, "launch.Proxy"},
		{"rate too high", func(s *Settings) { s.Launch.RateLimit = 5000 }, "launch.RateLimit"},
		{"rate negative", func(s *Settings) { s.Launch.RateLimit = -1 }, "launch.RateLimit"},
		{"rate too low", func(s *Settings) { s.Launch.RateLimit = 0.01 }, "launch.RateLimit"},
		{"bad intensity", func(s *Settings) { s.Launch.Intensity = "nuclear" }, "launch.Intensity"},
		{"bad preset", func(s *Settings) { s.Launch.Preset = "huge" }, "launch.Preset"},
		{"bad severity", func(s *Settings) { s.Launch.NucleiSeverity = "high,urgent" }, "launch.NucleiSeverity"},
		{"negative threads", func(s *Settings) { s.Launch.Threads = -1 }, "launch.Threads"},
		{"negative body", func(s *Settings) { s.Launch.EvidenceMaxBody = -5 }, "launch.EvidenceMaxBody"},
		{"retries negative", func(s *Settings) { s.Launch.Retries = intp(-1) }, "launch.Retries"},
		{"retries too big", func(s *Settings) { s.Launch.Retries = intp(101) }, "launch.Retries"},
		{"relative wordlist", func(s *Settings) { s.Launch.Wordlist = "w.txt" }, "launch.Wordlist"},
		{"relative resolvers", func(s *Settings) { s.Launch.Resolvers = "r.txt" }, "launch.Resolvers"},
		{"multiline ua", func(s *Settings) { s.Launch.UserAgent = "a\nb" }, "launch.UserAgent"},
		{"long team", func(s *Settings) { s.Launch.Team = strings.Repeat("x", 300) }, "launch.Team"},
		{"bad density", func(s *Settings) { s.App.Density = "tiny" }, "app.density"},
		{"bad theme", func(s *Settings) { s.App.PDFTheme = "blue" }, "app.pdfTheme"},
		{"bad app theme", func(s *Settings) { s.App.Theme = "purple" }, "app.theme"},
		{"relative tool dir", func(s *Settings) { s.Paths.ToolDirs = []string{"bin"} }, "paths.toolDirs"},
		{"missing tool dir", func(s *Settings) { s.Paths.ToolDirs = []string{filepath.Join(good, "nope")} }, "paths.toolDirs"},
		{"tool dir is file", func(s *Settings) { s.Paths.ToolDirs = []string{file} }, "paths.toolDirs"},
		{"tool dir colon", func(s *Settings) { s.Paths.ToolDirs = []string{good + ":/usr/bin"} }, "paths.toolDirs"},
		{"too many dirs", func(s *Settings) { s.Paths.ToolDirs = many }, "paths.toolDirs"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, path := newStore(t)
			s := Defaults()
			c.mod(&s)
			_, err := st.Save(s)
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %v", err)
			}
			if ve.Fields[c.key] == "" || !strings.Contains(ve.Error(), c.key) {
				t.Errorf("fields = %v, want key %s", ve.Fields, c.key)
			}
			if _, err := os.Stat(path); err == nil {
				t.Error("rejected Save wrote a file")
			}
		})
	}
}

func TestProxyCredentialMessage(t *testing.T) {
	s := Defaults()
	s.Launch.Proxy = "socks5://u:p@h.example:1080"
	_, err := Validate(s)
	var ve *ValidationError
	if !errors.As(err, &ve) || !strings.Contains(ve.Fields["launch.Proxy"], "credentials are not saved") {
		t.Fatalf("err = %v", err)
	}
}

func TestBoundaryValuesAccepted(t *testing.T) {
	s := Defaults()
	s.Launch.Retries = intp(0)
	s.Launch.RateLimit = 0.1
	s.Launch.Proxy = "socks5h://[::1]:9050"
	s.Launch.NucleiSeverity = "critical,info"
	got, err := Validate(s)
	if err != nil {
		t.Fatal(err)
	}
	if got.Launch.NucleiSeverity != "info,critical" {
		t.Errorf("severity = %q", got.Launch.NucleiSeverity)
	}
	s.Launch.Retries = intp(100)
	if _, err := Validate(s); err != nil {
		t.Fatal(err)
	}
}

func TestLoadStripsProxyUserinfo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	doc := `{"schema":1,"launch":{"Proxy":"http://user:pa%40ss@10.0.0.1:3128","Threads":7},"headers":["X: secret"]}`
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	g := st.Get()
	if g.Launch.Proxy != "http://10.0.0.1:3128" || g.Launch.Threads != 7 {
		t.Errorf("launch = %+v", g.Launch)
	}
	if g.Launch.Preset != "standard" || g.App.Density != "comfortable" {
		t.Errorf("missing keys not defaulted: %+v", g)
	}
}

func TestLoadFillsMissingAppTheme(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	doc := `{"schema":1,"app":{"density":"compact","pdfTheme":"dark"}}`
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if g := st.Get(); g.App.Theme != "dark" || g.App.Density != "compact" || g.App.PDFTheme != "dark" {
		t.Errorf("app = %+v", g.App)
	}
}

func TestLoadAndSaveKeepAppTheme(t *testing.T) {
	st, path := newStore(t)
	for _, theme := range []string{"system", "light", "dark"} {
		s := Defaults()
		s.App.Theme = theme
		if _, err := st.Save(s); err != nil {
			t.Fatalf("%s: %v", theme, err)
		}
		st2, err := Open(path)
		if err != nil || st2.Get().App.Theme != theme {
			t.Fatalf("reopen %s: %+v %v", theme, st2.Get().App, err)
		}
	}
	s := Defaults()
	s.App.Theme = "light"
	if _, err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Reset(); err != nil {
		t.Fatal(err)
	}
	if g := st.Get(); g.App.Theme != "dark" {
		t.Errorf("reset theme = %q", g.App.Theme)
	}
}

func TestLoadRepairsBadAppThemeOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	doc := `{"schema":1,"launch":{"Threads":9},"app":{"density":"compact","theme":"purple"}}`
	_ = os.WriteFile(path, []byte(doc), 0o600)
	st, err := Open(path)
	if err == nil {
		t.Fatal("want error describing reset fields")
	}
	if g := st.Get(); g.App.Theme != "dark" || g.App.Density != "compact" || g.Launch.Threads != 9 {
		t.Errorf("got %+v", g)
	}
}

func TestLoadRepairsInvalidFieldsIndividually(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	doc := `{"schema":1,"launch":{"Intensity":"bogus","Threads":9},"app":{"density":"compact"},"paths":{"toolDirs":["/definitely/not/here"]}}`
	_ = os.WriteFile(path, []byte(doc), 0o600)
	st, err := Open(path)
	if err == nil {
		t.Fatal("want error describing reset fields")
	}
	g := st.Get()
	if g.Launch.Intensity != "intrusive" || g.Launch.Threads != 9 || g.App.Density != "compact" || len(g.Paths.ToolDirs) != 0 {
		t.Errorf("got %+v", g)
	}
}

func TestCorruptFileGivesDefaultsAndError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	_ = os.WriteFile(path, []byte("{not json"), 0o600)
	st, err := Open(path)
	if err == nil || st == nil {
		t.Fatalf("st %v err %v", st, err)
	}
	if !reflect.DeepEqual(st.Get(), Defaults()) {
		t.Errorf("got %+v", st.Get())
	}
	if _, err := st.Save(Defaults()); err != nil {
		t.Errorf("store unusable: %v", err)
	}
}

func TestFutureSchemaNotOverwrittenByOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	doc := `{"schema":2,"launch":{"Threads":3}}`
	_ = os.WriteFile(path, []byte(doc), 0o600)
	st, err := Open(path)
	if err == nil || !strings.Contains(err.Error(), "schema 2") {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(st.Get(), Defaults()) {
		t.Errorf("got %+v", st.Get())
	}
	if b, _ := os.ReadFile(path); string(b) != doc {
		t.Errorf("file rewritten: %s", b)
	}
	if _, err := st.Save(Defaults()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) == doc {
		t.Error("explicit Save did not overwrite")
	}
}

func TestResetAndSetRefreshIPIntel(t *testing.T) {
	st, path := newStore(t)
	s := Defaults()
	s.Launch.Threads = 9
	if _, err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRefreshIPIntel(true); err != nil {
		t.Fatal(err)
	}
	st2, _ := Open(path)
	if g := st2.Get(); !g.Data.RefreshIPIntelNextRun || g.Launch.Threads != 9 {
		t.Errorf("got %+v", g)
	}
	r, err := st.Reset()
	if err != nil || !reflect.DeepEqual(r, Defaults()) {
		t.Fatalf("reset %+v %v", r, err)
	}
	st3, _ := Open(path)
	if !reflect.DeepEqual(st3.Get(), Defaults()) {
		t.Errorf("persisted %+v", st3.Get())
	}
}

func TestGetAndToolDirsReturnCopies(t *testing.T) {
	st, _ := newStore(t)
	d := t.TempDir()
	s := Defaults()
	s.Paths.ToolDirs = []string{d}
	s.Launch.Retries = intp(1)
	if _, err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	g := st.Get()
	g.Paths.ToolDirs[0] = "/mutated"
	*g.Launch.Retries = 50
	st.ToolDirs()[0] = "/mutated"
	if got := st.Get(); got.Paths.ToolDirs[0] != d || *got.Launch.Retries != 1 {
		t.Errorf("store mutated: %+v", got)
	}
}

func TestInMemoryStore(t *testing.T) {
	st, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(st.Get(), Defaults()) {
		t.Error("not defaults")
	}
	if _, err := st.Save(Defaults()); err == nil {
		t.Error("Save on in-memory store succeeded")
	}
	if _, err := st.Reset(); err == nil {
		t.Error("Reset on in-memory store succeeded")
	}
	if err := st.SetRefreshIPIntel(true); err == nil {
		t.Error("SetRefreshIPIntel on in-memory store succeeded")
	}
	if st.Get().Data.RefreshIPIntelNextRun {
		t.Error("failed write changed state")
	}
}

func TestDefaultPath(t *testing.T) {
	p, err := DefaultPath()
	if err != nil {
		t.Skip(err)
	}
	if filepath.Base(p) != "settings.json" || filepath.Base(filepath.Dir(p)) != "bounty-run-desktop" {
		t.Errorf("path = %s", p)
	}
}
