package ai

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestPresets(t *testing.T) {
	if DefaultProvider != "venice" {
		t.Fatalf("DefaultProvider = %q", DefaultProvider)
	}
	if DefaultModel != "deepseek-v4-1-flash-1017" {
		t.Fatalf("DefaultModel = %q", DefaultModel)
	}
	p, ok := PresetFor("venice")
	if !ok || p.Endpoint != "https://api.venice.ai/api/v1" || p.DefaultModel != DefaultModel || !p.KeyRequired {
		t.Fatalf("venice preset = %+v", p)
	}
	if p.DefaultModel == "default" {
		t.Fatal("venice must pin a model")
	}
	o, _ := PresetFor("ollama")
	if o.Endpoint != "http://localhost:11434/v1" || o.KeyRequired {
		t.Fatalf("ollama preset = %+v", o)
	}
	a, _ := PresetFor("anthropic")
	if !a.KeyRequired || a.DefaultModel != ModelProse {
		t.Fatalf("anthropic preset = %+v", a)
	}
	if ModelFast != "claude-haiku-5-5" || ModelProse != "claude-sonnet-5-5" || ModelCritical != "claude-opus-5-5" {
		t.Fatal("anthropic model constants wrong")
	}
	if _, ok := PresetFor("nope"); ok {
		t.Fatal("unknown preset found")
	}
}

func TestNewValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		key  string
		ok   bool
	}{
		{"venice default no key", Config{}, "", false},
		{"venice default key", Config{}, "k", true},
		{"anthropic no key", Config{Provider: "anthropic"}, "", false},
		{"anthropic key", Config{Provider: "anthropic"}, "k", true},
		{"ollama no key", Config{Provider: "ollama"}, "", true},
		{"openai needs endpoint", Config{Provider: "openai"}, "", false},
		{"openai ok", Config{Provider: "openai", Endpoint: "https://x.example/v1"}, "", true},
		{"bad scheme", Config{Provider: "openai", Endpoint: "file:///etc"}, "", false},
		{"no host", Config{Provider: "openai", Endpoint: "http://"}, "", false},
		{"unknown", Config{Provider: "zzz"}, "k", false},
	}
	for _, c := range cases {
		_, err := New(c.cfg, c.key)
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v ok=%v", c.name, err, c.ok)
		}
	}
}

func TestNewResolvesVeniceDefaults(t *testing.T) {
	p, err := New(Config{}, "k")
	if err != nil {
		t.Fatal(err)
	}
	oc, ok := p.(*openAIClient)
	if !ok {
		t.Fatalf("got %T", p)
	}
	if oc.endpoint != "https://api.venice.ai/api/v1" || oc.model != DefaultModel {
		t.Fatalf("endpoint=%q model=%q", oc.endpoint, oc.model)
	}
}

func TestSecretRedacts(t *testing.T) {
	s := Secret("sk-supersecret")
	for _, out := range []string{
		s.String(), fmt.Sprintf("%v", s), fmt.Sprintf("%+v", s), fmt.Sprintf("%#v", s), fmt.Sprintf("%s", s),
		fmt.Sprintf("%v", struct{ K Secret }{s}),
	} {
		if strings.Contains(out, "supersecret") {
			t.Fatalf("leaked: %q", out)
		}
	}
	b, _ := s.MarshalJSON()
	if strings.Contains(string(b), "supersecret") {
		t.Fatal("json leaked")
	}
	if s.Reveal() != "sk-supersecret" {
		t.Fatal("Reveal broken")
	}
}

func TestScrub(t *testing.T) {
	if got := scrub("Bearer abc123 and abc123", "abc123"); strings.Contains(got, "abc123") {
		t.Fatal(got)
	}
	if got := scrub("hello", ""); got != "hello" {
		t.Fatal(got)
	}
	err := scrubError(errors.New("boom abc123"), "abc123")
	if strings.Contains(err.Error(), "abc123") {
		t.Fatal(err)
	}
}

func TestHTTPClientTransport(t *testing.T) {
	tr, ok := newHTTPClient().Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T", newHTTPClient().Transport)
	}
	if tr.Proxy != nil {
		t.Fatal("Proxy must be nil")
	}
}
