package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

var sidecarKey = CacheKey{PromptVersion: "p1", Model: "m1", Provider: "venice"}

func TestSidecarRoundTripAndFormat(t *testing.T) {
	run := t.TempDir()
	s, err := NewSidecar(run, "triage")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Get("fp1", sidecarKey); ok || err != nil {
		t.Fatalf("empty store: ok=%v err=%v", ok, err)
	}
	if err := s.Put("fp1", sidecarKey, json.RawMessage(`{"priority":7}`)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(run, "ai", "triage.json"))
	if err != nil {
		t.Fatal(err)
	}
	doc := decode(t, b)
	if doc["v"] != float64(1) || doc["model"] != "m1" || doc["provider"] != "venice" || doc["prompt_version"] != "p1" {
		t.Fatalf("header = %s", b)
	}
	// by_fp holds the result itself: the engine overlay reader reads it directly.
	if got := doc["by_fp"].(map[string]any)["fp1"].(map[string]any)["priority"]; got != float64(7) {
		t.Fatalf("by_fp = %s", b)
	}
	reopened, _ := NewSidecar(run, "triage")
	raw, ok, err := reopened.Get("fp1", sidecarKey)
	if err != nil || !ok || decode(t, raw)["priority"] != float64(7) {
		t.Fatalf("cache hit: ok=%v err=%v raw=%s", ok, err, raw)
	}
}

func TestSidecarCacheKey(t *testing.T) {
	s, _ := NewSidecar(t.TempDir(), "triage")
	other := CacheKey{PromptVersion: "p1", Model: "m2", Provider: "venice"}
	if err := s.Put("fp1", sidecarKey, json.RawMessage(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.Put("fp2", other, json.RawMessage(`{"a":2}`)); err != nil {
		t.Fatal(err)
	}
	// A later write with another model must not invalidate fp1.
	if _, ok, _ := s.Get("fp1", sidecarKey); !ok {
		t.Fatal("fp1 lost its cache entry")
	}
	for name, k := range map[string]CacheKey{
		"model":  other,
		"prompt": {PromptVersion: "p2", Model: "m1", Provider: "venice"},
	} {
		if _, ok, _ := s.Get("fp1", k); ok {
			t.Errorf("%s change still hit", name)
		}
	}
}

func TestSidecarPermissionsAndNoLeftovers(t *testing.T) {
	run := t.TempDir()
	s, _ := NewSidecar(run, "triage")
	var wg sync.WaitGroup
	for _, fp := range []string{"a", "b", "c", "d", "e", "f"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			other, _ := NewSidecar(run, "triage")
			if err := other.Put(fp, sidecarKey, json.RawMessage(`{}`)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for _, fp := range []string{"a", "b", "c", "d", "e", "f"} {
		if _, ok, err := s.Get(fp, sidecarKey); !ok || err != nil {
			t.Errorf("%s: concurrent write lost (ok=%v err=%v)", fp, ok, err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(run, "ai"))
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(filepath.Join(run, "ai", "triage.json"))
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v", info.Mode().Perm())
		}
	}
}

func TestSidecarRejectsBadInput(t *testing.T) {
	run := t.TempDir()
	for _, name := range []string{"", "..", "../x", "a/b", "consent", "Triage", ".hidden"} {
		if _, err := NewSidecar(run, name); err == nil {
			t.Errorf("feature %q accepted", name)
		}
	}
	if _, err := NewSidecar("", "triage"); err == nil {
		t.Error("empty run dir accepted")
	}
	s, _ := NewSidecar(run, "triage")
	if err := s.Put("", sidecarKey, json.RawMessage(`{}`)); err == nil {
		t.Error("empty fingerprint accepted")
	}
	if err := s.Put("fp", sidecarKey, json.RawMessage(`{`)); err == nil {
		t.Error("invalid JSON accepted")
	}
}

func TestSidecarLeavesUnreadableFileAlone(t *testing.T) {
	for _, content := range []string{`{"v":2,"by_fp":{}}`, `not json`} {
		run := t.TempDir()
		path := filepath.Join(run, "ai", "triage.json")
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		_ = os.WriteFile(path, []byte(content), 0o600)
		s, _ := NewSidecar(run, "triage")
		if _, ok, err := s.Get("fp", sidecarKey); ok || err == nil {
			t.Errorf("%q: ok=%v err=%v", content, ok, err)
		}
		if err := s.Put("fp", sidecarKey, json.RawMessage(`{}`)); err == nil {
			t.Errorf("%q: overwritten", content)
		}
		if b, _ := os.ReadFile(path); string(b) != content {
			t.Errorf("%q: changed to %q", content, b)
		}
	}
}

func TestSidecarPutTopAddsOverlayFields(t *testing.T) {
	dir := t.TempDir()
	s, err := NewSidecar(dir, "summary")
	if err != nil {
		t.Fatal(err)
	}
	key := CacheKey{PromptVersion: "p1", Model: "m", Provider: "venice"}
	if err := s.PutTop("h1", key, []byte(`{"a":1}`), map[string]any{"paragraphs": []string{"one"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "ai", "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		V          int
		Paragraphs []string
		ByFP       map[string]any `json:"by_fp"`
	}
	if err := json.Unmarshal(b, &doc); err != nil || doc.V != 1 || len(doc.Paragraphs) != 1 || doc.ByFP["h1"] == nil {
		t.Fatalf("doc = %s (%v)", b, err)
	}
	if _, ok, err := s.Get("h1", key); !ok || err != nil {
		t.Fatalf("get: %v %v", ok, err)
	}
	if err := s.PutTop("h1", key, []byte(`{}`), map[string]any{"v": 2}); err == nil {
		t.Fatal("an overlay field must not replace a header field")
	}
}

func TestSidecarLatestIgnoresWhatProducedIt(t *testing.T) {
	s, err := NewSidecar(t.TempDir(), "submission")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Latest("fp"); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := s.Put("fp", CacheKey{PromptVersion: "v9", Model: "m"}, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	raw, ok, err := s.Latest("fp")
	if err != nil || !ok || !strings.Contains(string(raw), `1`) {
		t.Fatal(string(raw), ok, err)
	}
}

func TestSidecarPutAll(t *testing.T) {
	dir := t.TempDir()
	s, err := NewSidecar(dir, "narrative")
	if err != nil {
		t.Fatal(err)
	}
	key := CacheKey{PromptVersion: "p1", Model: "m", Provider: "v"}
	if err := s.PutAll(key, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ai", "narrative.json")); !os.IsNotExist(err) {
		t.Fatalf("an empty PutAll created the file: %v", err)
	}
	if err := s.PutAll(key, map[string]json.RawMessage{"a": json.RawMessage(`1`), "b": json.RawMessage(`2`)}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"a": "1", "b": "2"} {
		raw, ok, err := s.Get(id, key)
		if err != nil || !ok || string(raw) != want {
			t.Fatalf("%s: %s %v %v", id, raw, ok, err)
		}
	}
	if err := s.PutAll(key, map[string]json.RawMessage{"c": json.RawMessage(`3`), "": json.RawMessage(`4`)}); err == nil {
		t.Fatal("an empty id was accepted")
	}
	if _, ok, _ := s.Get("c", key); ok {
		t.Fatal("a refused PutAll wrote part of its results")
	}
}
