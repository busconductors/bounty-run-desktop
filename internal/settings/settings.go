// Package settings persists the app's user settings (launch defaults, app
// preferences, tool directories, AI provider) to a JSON file in the user config dir.
//
// Secrets are never stored: there is no Headers field, and a proxy is saved
// only without credentials. The package has no Wails dependency.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/busconductors/bounty-run/core/engine"
)

// SchemaVersion is the settings.json schema this build reads and writes.
const SchemaVersion = 2

const (
	maxToolDirs  = 16
	maxStringLen = 256
	maxPathLen   = 4096
	maxRetries   = 100
)

var (
	presets     = []string{"quick", "standard", "deep"}
	intensities = []string{"passive", "active", "intrusive"}
	densities   = []string{"comfortable", "compact"}
	pdfThemes   = []string{"light", "dark"}
	themes      = []string{"system", "dark", "light"}
	severities  = []string{"info", "low", "medium", "high", "critical"}
)

// Settings is the persisted settings document.
type Settings struct {
	Schema int    `json:"schema"`
	Launch Launch `json:"launch"`
	App    App    `json:"app"`
	Paths  Paths  `json:"paths"`
	Data   Data   `json:"data"`
	AI     AI     `json:"ai"`
}

// Launch holds the defaults that pre-fill the Launch form. Zero means the
// engine default (no flag emitted). There is deliberately no Headers field.
type Launch struct {
	Preset          string
	Intensity       string
	Proxy           string
	UserAgent       string
	RateLimit       float64
	Threads         int
	Timeout         int
	Wordlist        string
	Resolvers       string
	DNSRate         int
	MaxHosts        int
	NucleiSeverity  string
	NucleiC         int
	NucleiTimeout   int
	MaxParamURLs    int
	Retries         *int
	EvidenceMaxBody int
	NoTrack         bool
	PreparedBy      string
	Team            string
}

// App holds display preferences.
type App struct {
	Density  string `json:"density"`
	PDFTheme string `json:"pdfTheme"`
	Theme    string `json:"theme"`
}

// Paths holds extra directories prepended to the engine's PATH.
type Paths struct {
	ToolDirs []string `json:"toolDirs"`
}

// Data holds one-shot data flags.
type Data struct {
	RefreshIPIntelNextRun bool `json:"refreshIPIntelNextRun"`
}

// Defaults returns the settings used when no file exists.
func Defaults() Settings {
	return Settings{
		Schema: SchemaVersion,
		Launch: Launch{Preset: "standard", Intensity: "intrusive"},
		App:    App{Density: "comfortable", PDFTheme: "light", Theme: "dark"},
		Paths:  Paths{ToolDirs: []string{}},
		AI:     defaultAI(),
	}
}

// DefaultPath returns <user config dir>/bounty-run-desktop/settings.json.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("settings path: %w", err)
	}
	return filepath.Join(dir, "bounty-run-desktop", "settings.json"), nil
}

// ValidationError carries one message per invalid field, keyed by JSON path
// (for example "launch.Proxy" or "paths.toolDirs").
type ValidationError struct {
	Fields map[string]string
}

// Error summarizes the invalid fields in key order.
func (e *ValidationError) Error() string {
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ": " + e.Fields[k]
	}
	return "invalid settings: " + strings.Join(parts, "; ")
}

// Validate normalizes s and checks every field. On failure it returns a
// *ValidationError listing all bad fields (the returned Settings is then
// only partially normalized and must not be used).
func Validate(s Settings) (Settings, error) {
	f := map[string]string{}
	s.Schema = SchemaVersion
	l := &s.Launch

	l.Preset = oneOf(f, "launch.Preset", l.Preset, "standard", presets)
	l.Intensity = oneOf(f, "launch.Intensity", l.Intensity, "intrusive", intensities)
	s.App.Density = oneOf(f, "app.density", s.App.Density, "comfortable", densities)
	s.App.PDFTheme = oneOf(f, "app.pdfTheme", s.App.PDFTheme, "light", pdfThemes)
	s.App.Theme = oneOf(f, "app.theme", s.App.Theme, "dark", themes)

	l.Proxy = text(f, "launch.Proxy", l.Proxy, maxStringLen)
	if _, bad := f["launch.Proxy"]; !bad && l.Proxy != "" {
		if _, err := engine.ParseProxy(l.Proxy); err != nil {
			f["launch.Proxy"] = err.Error()
		} else if hasUserinfo(l.Proxy) {
			f["launch.Proxy"] = "Proxy credentials are not saved; enter them per run on the Launch form."
		}
	}
	if err := engine.CheckRateLimit(l.RateLimit); err != nil {
		f["launch.RateLimit"] = err.Error()
	}

	l.UserAgent = text(f, "launch.UserAgent", l.UserAgent, maxStringLen)
	l.PreparedBy = text(f, "launch.PreparedBy", l.PreparedBy, maxStringLen)
	l.Team = text(f, "launch.Team", l.Team, maxStringLen)
	l.Wordlist = absPath(f, "launch.Wordlist", l.Wordlist)
	l.Resolvers = absPath(f, "launch.Resolvers", l.Resolvers)

	for name, v := range map[string]int{
		"Threads": l.Threads, "Timeout": l.Timeout, "DNSRate": l.DNSRate, "MaxHosts": l.MaxHosts,
		"NucleiC": l.NucleiC, "NucleiTimeout": l.NucleiTimeout, "MaxParamURLs": l.MaxParamURLs,
		"EvidenceMaxBody": l.EvidenceMaxBody,
	} {
		if v < 0 {
			f["launch."+name] = "must be 0 or greater"
		}
	}
	if l.Retries != nil && (*l.Retries < 0 || *l.Retries > maxRetries) {
		f["launch.Retries"] = fmt.Sprintf("must be between 0 and %d", maxRetries)
	}
	l.NucleiSeverity = severityCSV(f, l.NucleiSeverity)
	s.Paths.ToolDirs = toolDirs(f, s.Paths.ToolDirs)
	s.AI = validateAI(f, s.AI)

	if len(f) > 0 {
		return s, &ValidationError{Fields: f}
	}
	return s, nil
}

func oneOf(f map[string]string, key, v, def string, allowed []string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return def
	}
	if !slices.Contains(allowed, v) {
		f[key] = "must be one of " + strings.Join(allowed, ", ")
	}
	return v
}

// text trims v and rejects control characters (so also newlines) and overlong values.
func text(f map[string]string, key, v string, limit int) string {
	v = strings.TrimSpace(v)
	if len(v) > limit {
		f[key] = fmt.Sprintf("must be at most %d bytes", limit)
	} else if strings.IndexFunc(v, unicode.IsControl) >= 0 {
		f[key] = "must be a single line without control characters"
	}
	return v
}

func absPath(f map[string]string, key, v string) string {
	v = text(f, key, v, maxPathLen)
	if _, bad := f[key]; bad || v == "" {
		return v
	}
	if !filepath.IsAbs(v) {
		f[key] = "must be an absolute path"
	}
	return v
}

// hasUserinfo reports whether a scheme://netloc proxy URL carries credentials.
func hasUserinfo(p string) bool {
	_, rest, _ := strings.Cut(p, "://")
	netloc, _, _ := strings.Cut(rest, "/")
	return strings.Contains(netloc, "@")
}

// stripUserinfo drops "user:pass@" from a scheme://netloc proxy URL.
func stripUserinfo(p string) string {
	scheme, rest, ok := strings.Cut(p, "://")
	if !ok {
		return p
	}
	netloc, tail, slash := strings.Cut(rest, "/")
	if i := strings.LastIndexByte(netloc, '@'); i >= 0 {
		netloc = netloc[i+1:]
	}
	if slash {
		return scheme + "://" + netloc + "/" + tail
	}
	return scheme + "://" + netloc
}

func severityCSV(f map[string]string, v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	have := map[string]bool{}
	for _, p := range strings.Split(v, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if !slices.Contains(severities, p) {
			f["launch.NucleiSeverity"] = "must be a comma-separated subset of " + strings.Join(severities, ", ")
			return v
		}
		have[p] = true
	}
	var out []string
	for _, s := range severities {
		if have[s] {
			out = append(out, s)
		}
	}
	return strings.Join(out, ",")
}

func toolDirs(f map[string]string, dirs []string) []string {
	out := []string{}
	if len(dirs) > maxToolDirs {
		f["paths.toolDirs"] = fmt.Sprintf("at most %d directories", maxToolDirs)
		return out
	}
	for _, d := range dirs {
		if msg := checkToolDir(&d); msg != "" {
			f["paths.toolDirs"] = fmt.Sprintf("%q: %s", d, msg)
			return out
		}
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// checkToolDir cleans *d in place and returns a problem description or "".
func checkToolDir(d *string) string {
	*d = strings.TrimSpace(*d)
	switch {
	case strings.IndexFunc(*d, unicode.IsControl) >= 0:
		return "must not contain control characters"
	case len(*d) > maxPathLen:
		return "path too long"
	case strings.ContainsRune(*d, os.PathListSeparator):
		return fmt.Sprintf("must not contain %q", string(os.PathListSeparator))
	case !filepath.IsAbs(*d):
		return "must be an absolute path"
	}
	*d = filepath.Clean(*d)
	if fi, err := os.Stat(*d); err != nil || !fi.IsDir() {
		return "must be an existing directory"
	}
	return ""
}

// Store holds the current settings and persists them. All methods are safe for
// concurrent use. A Store opened on path "" is in-memory: Get and ToolDirs work
// but every write method returns an error.
type Store struct {
	mu   sync.Mutex
	path string
	cur  Settings
}

// Open loads the settings file at path. A missing file yields defaults and a
// nil error. A corrupt file or a schema newer than SchemaVersion yields
// defaults and a non-nil error; the file is left untouched and the store stays
// usable (the next explicit Save overwrites it). Otherwise loaded values are
// repaired: a proxy's credentials are stripped, and any other field that fails
// validation falls back to its default, with the returned error listing them.
func Open(path string) (*Store, error) {
	st := &Store{path: path, cur: Defaults()}
	if path == "" {
		return st, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("read settings: %w", err)
	}
	s := Defaults()
	if err := json.Unmarshal(b, &s); err != nil {
		return st, fmt.Errorf("settings file %s is corrupt, using defaults: %w", path, err)
	}
	if s.Schema > SchemaVersion {
		return st, fmt.Errorf("settings file %s has schema %d (this build reads %d), using defaults", path, s.Schema, SchemaVersion)
	}
	s.Launch.Proxy = stripUserinfo(strings.TrimSpace(s.Launch.Proxy))
	v, err := Validate(s)
	var ve *ValidationError
	if errors.As(err, &ve) {
		v = repair(s, ve)
		return st.adopt(v), fmt.Errorf("settings file %s: %w; those fields were reset", path, err)
	}
	return st.adopt(v), nil
}

func (st *Store) adopt(s Settings) *Store {
	st.cur = s
	return st
}

// repair resets each invalid field of s to its default and revalidates; if
// that still fails it falls back to wholesale defaults.
func repair(s Settings, ve *ValidationError) Settings {
	def := Defaults()
	lv, dv := reflect.ValueOf(&s.Launch).Elem(), reflect.ValueOf(def.Launch)
	for key := range ve.Fields {
		switch {
		case strings.HasPrefix(key, "ai."):
			s.AI = def.AI // reset whole: the fields only make sense together
		case key == "paths.toolDirs":
			s.Paths.ToolDirs = []string{}
		case key == "app.density":
			s.App.Density = def.App.Density
		case key == "app.pdfTheme":
			s.App.PDFTheme = def.App.PDFTheme
		case key == "app.theme":
			s.App.Theme = def.App.Theme
		case strings.HasPrefix(key, "launch."):
			if fv := lv.FieldByName(strings.TrimPrefix(key, "launch.")); fv.IsValid() {
				fv.Set(dv.FieldByName(strings.TrimPrefix(key, "launch.")))
			}
		}
	}
	if v, err := Validate(s); err == nil {
		return v
	}
	return def
}

// Path returns the settings file path ("" for an in-memory store).
func (st *Store) Path() string { return st.path }

// Get returns a copy of the current settings.
func (st *Store) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return clone(st.cur)
}

// ToolDirs returns a copy of the configured tool directories (never nil).
func (st *Store) ToolDirs() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return slices.Clone(st.cur.Paths.ToolDirs)
}

// Save validates s, writes it atomically and returns the normalized value. On
// a validation error nothing is written and the error is a *ValidationError.
func (st *Store) Save(s Settings) (Settings, error) {
	v, err := Validate(clone(s))
	if err != nil {
		return Settings{}, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := st.write(v); err != nil {
		return Settings{}, err
	}
	st.cur = v
	return clone(v), nil
}

// AddToolDir appends dir to the tool directories and persists them. A directory
// already listed is left as is.
func (st *Store) AddToolDir(dir string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	n := clone(st.cur)
	f := map[string]string{}
	n.Paths.ToolDirs = toolDirs(f, append(n.Paths.ToolDirs, dir))
	if len(f) > 0 {
		return &ValidationError{Fields: f}
	}
	if err := st.write(n); err != nil {
		return err
	}
	st.cur = n
	return nil
}

// Reset writes the defaults and returns them.
func (st *Store) Reset() (Settings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	d := Defaults()
	if err := st.write(d); err != nil {
		return Settings{}, err
	}
	st.cur = d
	return clone(d), nil
}

// SetRefreshIPIntel persists only Data.RefreshIPIntelNextRun.
func (st *Store) SetRefreshIPIntel(on bool) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	n := clone(st.cur)
	n.Data.RefreshIPIntelNextRun = on
	if err := st.write(n); err != nil {
		return err
	}
	st.cur = n
	return nil
}

func clone(s Settings) Settings {
	s.Paths.ToolDirs = append([]string{}, s.Paths.ToolDirs...)
	if s.Launch.Retries != nil {
		r := *s.Launch.Retries
		s.Launch.Retries = &r
	}
	return s
}

// write persists s: dir 0700, temp file 0600 in the same dir, fsync, rename.
func (st *Store) write(s Settings) error {
	if st.path == "" {
		return errors.New("settings are in-memory only: no config directory is available")
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(st.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("save settings: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("save settings: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	if err := os.Rename(tmp.Name(), st.path); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return nil
}
