package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const venicePinned = "deepseek-v4-1-flash-1017"

func TestAIDefaultsAreDisabledVenice(t *testing.T) {
	a := Defaults().AI
	want := AI{Provider: "venice", Model: AIModels{Fast: venicePinned, Prose: venicePinned, Critical: venicePinned}, RunCapTokens: 200000}
	if a != want {
		t.Fatalf("AI defaults = %+v", a)
	}
}

func TestSchema1FileMigratesToDisabledAI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	_ = os.WriteFile(path, []byte(`{"schema":1,"launch":{"Threads":7},"app":{"density":"compact"}}`), 0o600)
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := st.Get()
	if got.Schema != 2 || got.Launch.Threads != 7 || got.App.Density != "compact" || got.AI != Defaults().AI {
		t.Fatalf("migrated = %+v", got)
	}
}

func TestAINormalisation(t *testing.T) {
	cases := []struct {
		name string
		in   AI
		want AIModels
	}{
		{"empty", AI{}, AIModels{venicePinned, venicePinned, venicePinned}},
		{"anthropic tiers", AI{Provider: "Anthropic"}, AIModels{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"}},
		{"ollama falls back to prose", AI{Provider: "ollama", Model: AIModels{Prose: "llama3.1:8b"}}, AIModels{"llama3.1:8b", "llama3.1:8b", "llama3.1:8b"}},
	}
	for _, c := range cases {
		s := Defaults()
		s.AI = c.in
		got, err := Validate(s)
		if err != nil || got.AI.Model != c.want || got.AI.RunCapTokens != 200000 {
			t.Errorf("%s: %+v err=%v", c.name, got.AI, err)
		}
	}
}

func TestAIValidation(t *testing.T) {
	cases := map[string]struct {
		in    AI
		field string
	}{
		"provider":              {AI{Provider: "zzz"}, "ai.provider"},
		"endpoint scheme":       {AI{Endpoint: "file:///etc/passwd"}, "ai.endpoint"},
		"endpoint credentials":  {AI{Endpoint: "https://user:pw@host/v1"}, "ai.endpoint"},
		"endpoint query":        {AI{Endpoint: "https://host/v1?api_key=abc"}, "ai.endpoint"},
		"model with space":      {AI{Model: AIModels{Fast: "a b"}}, "ai.model.fast"},
		"negative cap":          {AI{RunCapTokens: -1}, "ai.runCapTokens"},
		"huge cap":              {AI{RunCapTokens: 10_000_001}, "ai.runCapTokens"},
		"openai needs endpoint": {AI{Enabled: true, Provider: "openai", Model: AIModels{Prose: "m"}}, "ai.endpoint"},
		"ollama needs model":    {AI{Enabled: true, Provider: "ollama"}, "ai.model.prose"},
	}
	for name, c := range cases {
		s := Defaults()
		s.AI = c.in
		_, err := Validate(s)
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields[c.field] == "" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestBadAIBlockIsResetWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	_ = os.WriteFile(path, []byte(`{"schema":2,"launch":{"Threads":7},"ai":{"enabled":true,"sendBodies":true,"provider":"zzz"}}`), 0o600)
	st, err := Open(path)
	if err == nil {
		t.Fatal("want a repair error")
	}
	if got := st.Get(); got.AI != Defaults().AI || got.Launch.Threads != 7 {
		t.Fatalf("repaired = %+v", got)
	}
}

func TestSaveJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, _ := Open(path)
	ok, _ := json.Marshal(Defaults())
	if _, err := st.SaveJSON(ok); err != nil {
		t.Fatalf("a settings document must save: %v", err)
	}
	before, _ := os.ReadFile(path)
	for _, payload := range []string{
		`{"key":"sk-leak"}`,
		`{"ai":{"apiKey":"sk-leak"}}`,
		`{"ai":{"API_KEY":"sk-leak"}}`,
		`{"ai":{"model":{"token":"sk-leak"}}}`,
		`{"launch":{"clientSecret":"sk-leak"}}`,
		`{"extra":[{"Authorization":"sk-leak"}]}`,
	} {
		_, err := st.SaveJSON([]byte(payload))
		if err == nil || strings.Contains(err.Error(), "sk-leak") {
			t.Errorf("%s: err = %v", payload, err)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("a rejected payload changed the file: %s", after)
	}
	if _, err := st.SaveJSON([]byte(`{"ai":`)); err == nil {
		t.Fatal("bad JSON accepted")
	}
}
