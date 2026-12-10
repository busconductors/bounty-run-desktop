package settings

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
)

const (
	defaultRunCapTokens = 200_000
	maxRunCapTokens     = 10_000_000
)

// AI selects the language-model provider. It has no field for an API key:
// keys live in the OS keyring only (package secrets).
type AI struct {
	Enabled      bool     `json:"enabled"`
	Provider     string   `json:"provider"`
	Model        AIModels `json:"model"`
	Endpoint     string   `json:"endpoint"` // empty selects the provider's own
	SendBodies   bool     `json:"sendBodies"`
	RunCapTokens int      `json:"runCapTokens"`
}

// AIModels names the model per kind of work.
type AIModels struct {
	Fast     string `json:"fast"`
	Prose    string `json:"prose"`
	Critical string `json:"critical"`
}

var providers = []string{ai.ProviderVenice, ai.ProviderAnthropic, ai.ProviderOpenAI, ai.ProviderOllama}

func defaultAI() AI {
	fast, prose, critical := ai.DefaultModels(ai.DefaultProvider)
	return AI{
		Provider:     ai.DefaultProvider,
		Model:        AIModels{Fast: fast, Prose: prose, Critical: critical},
		RunCapTokens: defaultRunCapTokens,
	}
}

// validateAI normalizes a and records each bad field in f.
func validateAI(f map[string]string, a AI) AI {
	a.Provider = oneOf(f, "ai.provider", a.Provider, ai.DefaultProvider, providers)

	a.Endpoint = text(f, "ai.endpoint", a.Endpoint, maxStringLen)
	if _, bad := f["ai.endpoint"]; !bad && a.Endpoint != "" {
		u, err := url.Parse(a.Endpoint)
		switch {
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
			f["ai.endpoint"] = "must be an http(s) URL"
		case u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
			f["ai.endpoint"] = "must not contain credentials, a query or a fragment"
		}
	}

	fast, prose, critical := ai.DefaultModels(a.Provider)
	a.Model.Prose = modelName(f, "ai.model.prose", a.Model.Prose, prose)
	if fast == "" {
		fast, critical = a.Model.Prose, a.Model.Prose
	}
	a.Model.Fast = modelName(f, "ai.model.fast", a.Model.Fast, fast)
	a.Model.Critical = modelName(f, "ai.model.critical", a.Model.Critical, critical)

	switch {
	case a.RunCapTokens == 0:
		a.RunCapTokens = defaultRunCapTokens
	case a.RunCapTokens < 0 || a.RunCapTokens > maxRunCapTokens:
		f["ai.runCapTokens"] = fmt.Sprintf("must be between 1 and %d", maxRunCapTokens)
	}

	// A provider without a preset needs these before it can be switched on.
	if a.Enabled {
		preset, _ := ai.PresetFor(a.Provider)
		if _, bad := f["ai.endpoint"]; !bad && preset.OpenAICompat && preset.Endpoint == "" && a.Endpoint == "" {
			f["ai.endpoint"] = "is required for this provider"
		}
		if _, bad := f["ai.model.prose"]; !bad && a.Model.Prose == "" {
			f["ai.model.prose"] = "is required for this provider"
		}
	}
	return a
}

func modelName(f map[string]string, key, v, def string) string {
	v = text(f, key, v, maxStringLen)
	if v == "" {
		return def
	}
	if strings.IndexFunc(v, unicode.IsSpace) >= 0 {
		f[key] = "must not contain spaces"
	}
	return v
}

// secretName matches member names that would carry a credential.
var secretName = regexp.MustCompile(`(?i)^(key|.*api[-_]?key|.*secret.*|.*token|password|authorization)$`)

// secretMember returns the first credential-like member name in v, or "".
func secretMember(v any) string {
	switch v := v.(type) {
	case map[string]any:
		for name, child := range v {
			if secretName.MatchString(name) {
				return name
			}
			if found := secretMember(child); found != "" {
				return found
			}
		}
	case []any:
		for _, child := range v {
			if found := secretMember(child); found != "" {
				return found
			}
		}
	}
	return ""
}

// SaveJSON is Save for an untrusted payload: one containing a credential
// field is rejected whole rather than silently dropping the field.
func (st *Store) SaveJSON(raw []byte) (Settings, error) {
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return Settings{}, fmt.Errorf("settings payload is not valid JSON: %w", err)
	}
	if name := secretMember(doc); name != "" {
		return Settings{}, fmt.Errorf("settings never hold secrets: remove the %q field and set the key in the AI panel", name)
	}
	var s Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		return Settings{}, fmt.Errorf("settings payload: %w", err)
	}
	return st.Save(s)
}
