package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

const (
	sidecarVersion = 1
	sidecarDir     = "ai"
	// consentName is the one file in <run>/ai that is not a result sidecar.
	consentName = "consent"
)

var featureName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// sidecarMu serialises read-modify-write across all Sidecar values.
var sidecarMu sync.Mutex

// CacheKey identifies what produced a result. An entry is only reused when
// the prompt version and model both match.
type CacheKey struct {
	PromptVersion string `json:"prompt_version"`
	Model         string `json:"model"`
	Provider      string `json:"provider"`
}

// sidecarDoc is the on-disk form. The header fields describe the last write;
// Keys records them per fingerprint so that writing one entry with another
// model does not revalidate or invalidate the rest. ByFP holds the bare
// results, which is the shape the engine's report overlay reads.
type sidecarDoc struct {
	V             int                        `json:"v"`
	Model         string                     `json:"model"`
	Provider      string                     `json:"provider"`
	PromptVersion string                     `json:"prompt_version"`
	ByFP          map[string]json.RawMessage `json:"by_fp"`
	Keys          map[string]CacheKey        `json:"keys"`
}

// Sidecar is the fingerprint-keyed result store <run>/ai/<feature>.json.
type Sidecar struct{ path string }

// NewSidecar opens the store of one feature in a run directory. Nothing is
// created until the first Put.
func NewSidecar(runDir, feature string) (*Sidecar, error) {
	if runDir == "" {
		return nil, errors.New("ai: no run directory")
	}
	if !featureName.MatchString(feature) || feature == consentName || feature == usageName {
		return nil, fmt.Errorf("ai: invalid sidecar name %q", feature)
	}
	return &Sidecar{path: filepath.Join(runDir, sidecarDir, feature+".json")}, nil
}

func (s *Sidecar) load() (sidecarDoc, error) {
	doc := sidecarDoc{V: sidecarVersion}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return doc, fmt.Errorf("ai: read sidecar: %w", err)
	default:
		if err := json.Unmarshal(b, &doc); err != nil {
			return doc, fmt.Errorf("ai: sidecar %s is not valid: %w", filepath.Base(s.path), err)
		}
		if doc.V != sidecarVersion {
			return doc, fmt.Errorf("ai: sidecar %s has unsupported version %d", filepath.Base(s.path), doc.V)
		}
	}
	if doc.ByFP == nil {
		doc.ByFP = map[string]json.RawMessage{}
	}
	if doc.Keys == nil {
		doc.Keys = map[string]CacheKey{}
	}
	return doc, nil
}

// Get returns the cached result for fp if it was produced with the same
// prompt version and model.
func (s *Sidecar) Get(fp string, key CacheKey) (json.RawMessage, bool, error) {
	sidecarMu.Lock()
	defer sidecarMu.Unlock()
	doc, err := s.load()
	if err != nil {
		return nil, false, err
	}
	have := doc.Keys[fp]
	raw, ok := doc.ByFP[fp]
	if !ok || have.PromptVersion != key.PromptVersion || have.Model != key.Model {
		return nil, false, nil
	}
	return raw, true, nil
}

// Latest returns the result stored for fp, whatever produced it: for reading
// back what the user was shown (to export or accept it), never as a cache.
func (s *Sidecar) Latest(fp string) (json.RawMessage, bool, error) {
	sidecarMu.Lock()
	defer sidecarMu.Unlock()
	doc, err := s.load()
	if err != nil {
		return nil, false, err
	}
	raw, ok := doc.ByFP[fp]
	return raw, ok, nil
}

// Put stores the result for fp, replacing the file atomically.
func (s *Sidecar) Put(fp string, key CacheKey, result json.RawMessage) error {
	return s.PutTop(fp, key, result, nil)
}

// PutAll stores several results of one producer in a single write.
func (s *Sidecar) PutAll(key CacheKey, results map[string]json.RawMessage) error {
	for fp, result := range results {
		if err := checkEntry(fp, result); err != nil {
			return err
		}
	}
	if len(results) == 0 {
		return nil
	}
	sidecarMu.Lock()
	defer sidecarMu.Unlock()
	doc, err := s.load()
	if err != nil {
		return err
	}
	doc.Model, doc.Provider, doc.PromptVersion = key.Model, key.Provider, key.PromptVersion
	for fp, result := range results {
		doc.ByFP[fp] = result
		doc.Keys[fp] = key
	}
	return writeJSON(s.path, doc)
}

func checkEntry(fp string, result json.RawMessage) error {
	if fp == "" {
		return errors.New("ai: empty fingerprint")
	}
	if !json.Valid(result) {
		return errors.New("ai: result is not valid JSON")
	}
	return nil
}

// PutTop is Put with extra top-level members, for a sidecar the engine's
// report overlay reads outside by_fp. They last until the next write.
func (s *Sidecar) PutTop(fp string, key CacheKey, result json.RawMessage, top map[string]any) error {
	if err := checkEntry(fp, result); err != nil {
		return err
	}
	sidecarMu.Lock()
	defer sidecarMu.Unlock()
	doc, err := s.load()
	if err != nil {
		return err
	}
	doc.Model, doc.Provider, doc.PromptVersion = key.Model, key.Provider, key.PromptVersion
	doc.ByFP[fp] = result
	doc.Keys[fp] = key
	if len(top) == 0 {
		return writeJSON(s.path, doc)
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("ai: encode sidecar: %w", err)
	}
	var merged map[string]any
	if err := json.Unmarshal(b, &merged); err != nil {
		return fmt.Errorf("ai: encode sidecar: %w", err)
	}
	for name, v := range top {
		if _, taken := merged[name]; taken {
			return fmt.Errorf("ai: overlay field %q is reserved", name)
		}
		merged[name] = v
	}
	return writeJSON(s.path, merged)
}

// writeJSON writes v as a 0600 file through a temporary file and a rename.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("ai: encode %s: %w", filepath.Base(path), err)
	}
	return WritePrivate(path, append(b, '\n'))
}

// WritePrivate writes b as a 0600 file through a temporary file and a rename,
// which replaces a link at path instead of following it.
func WritePrivate(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("ai: create %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".*.tmp") // created 0600
	if err != nil {
		return fmt.Errorf("ai: write %s: %w", filepath.Base(path), err)
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("ai: write %s: %w", filepath.Base(path), err)
	}
	return nil
}
