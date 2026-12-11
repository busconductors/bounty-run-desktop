// Package ai holds the language-model provider abstraction, the per-feature
// result sidecars, the token budget and the untrusted-content wrapper. It
// never imports the scan engine and never touches the scan proxy.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Provider ids.
const (
	ProviderVenice    = "venice"
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"
	ProviderOllama    = "ollama"
)

// Defaults.
const (
	DefaultProvider = ProviderVenice
	// DefaultModel is the pinned Venice model; never the "default" alias.
	DefaultModel = "deepseek-v4-1-flash-1017"

	// Anthropic model tiers for fast, prose and critical work.
	ModelFast     = "claude-haiku-5-5"
	ModelProse    = "claude-sonnet-5-5"
	ModelCritical = "claude-opus-5-5"

	defaultMaxTokens = 1024
	schemaName       = "result"
)

// Message is one conversation turn. Role is "user" or "assistant".
type Message struct {
	Role    string
	Content string
}

// Request is a single structured-output completion.
type Request struct {
	System    string
	Messages  []Message
	Schema    json.RawMessage // JSON Schema of the expected result
	Model     string          // empty selects the provider default
	MaxTokens int             // zero selects a small default
}

// Usage is the token accounting reported by a provider.
type Usage struct {
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
}

// ErrBadOutput matches a reply that was received but holds no usable JSON.
var ErrBadOutput = errors.New("model output is not valid JSON")

// Provider produces schema-conforming JSON from a model.
type Provider interface {
	Complete(ctx context.Context, req Request) (json.RawMessage, Usage, error)
}

// Preset describes a provider id.
type Preset struct {
	ID           string
	Endpoint     string // empty when the user must supply one
	DefaultModel string
	KeyRequired  bool
	OpenAICompat bool   // false for the native Anthropic client
	Notice       string // privacy statement shown to the user
}

var presets = []Preset{
	{ID: ProviderVenice, Endpoint: "https://api.venice.ai/api/v1", DefaultModel: DefaultModel, KeyRequired: true, OpenAICompat: true,
		Notice: "Private mode - contractual no-retention, runs on partner GPUs"},
	{ID: ProviderAnthropic, DefaultModel: ModelProse, KeyRequired: true},
	{ID: ProviderOpenAI, OpenAICompat: true},
	{ID: ProviderOllama, Endpoint: "http://localhost:11434/v1", OpenAICompat: true},
}

// Presets returns the known provider presets.
func Presets() []Preset { return append([]Preset(nil), presets...) }

// PresetFor looks up a preset by provider id.
func PresetFor(id string) (Preset, bool) {
	for _, p := range presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// Config selects and tunes a provider. Empty fields fall back to the preset.
type Config struct {
	Provider string
	Endpoint string
	Model    string
}

// New builds the provider for cfg. key may be empty where the preset allows.
func New(cfg Config, key string) (Provider, error) {
	id := cfg.Provider
	if id == "" {
		id = DefaultProvider
	}
	preset, ok := PresetFor(id)
	if !ok {
		return nil, fmt.Errorf("ai: unknown provider %q", id)
	}
	if preset.KeyRequired && key == "" {
		return nil, fmt.Errorf("ai: provider %q requires an API key", id)
	}
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		endpoint = preset.Endpoint
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = preset.DefaultModel
	}
	if endpoint == "" && preset.OpenAICompat {
		return nil, fmt.Errorf("ai: provider %q requires an endpoint", id)
	}
	if endpoint != "" {
		if err := validateEndpoint(endpoint); err != nil {
			return nil, err
		}
	}
	if preset.OpenAICompat {
		c := newOpenAIClient(endpoint, model, key)
		c.venice = id == ProviderVenice
		return c, nil
	}
	return newAnthropicClient(endpoint, model, key), nil
}

func validateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("ai: endpoint must be an http(s) URL")
	}
	return nil
}

// Secret is an API key that never prints itself.
type Secret string

const redacted = "[redacted]"

func (Secret) String() string               { return redacted }
func (Secret) GoString() string             { return redacted }
func (s Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redacted)) }
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
func (s Secret) Reveal() string             { return string(s) }

// scrub removes every occurrence of key from s.
func scrub(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, redacted)
}

// scrubbedError carries a key-free message. Only context errors and
// ErrBadOutput are kept as the wrapped cause so errors.Is keeps working.
type scrubbedError struct {
	msg   string
	cause error
}

func (e *scrubbedError) Error() string { return e.msg }
func (e *scrubbedError) Unwrap() error { return e.cause }

func scrubError(err error, key string) error {
	if err == nil {
		return nil
	}
	var cause error
	switch {
	case errors.Is(err, context.Canceled):
		cause = context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		cause = context.DeadlineExceeded
	case errors.Is(err, ErrBadOutput):
		cause = ErrBadOutput
	}
	return &scrubbedError{msg: "ai: " + scrub(err.Error(), key), cause: cause}
}

// newHTTPClient returns a client that never uses environment proxies, so the
// scan proxy configuration cannot capture model traffic.
func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 3 * time.Minute,
		// Redirects are returned, not followed: they could carry the key
		// (x-api-key is forwarded across hosts) to somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 2 * time.Minute,
			MaxIdleConns:          4,
			IdleConnTimeout:       60 * time.Second,
		},
	}
}

func maxTokensOr(n int) int {
	if n <= 0 {
		return defaultMaxTokens
	}
	return n
}
