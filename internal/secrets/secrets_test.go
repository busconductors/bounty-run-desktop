package secrets

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

const key = "sk-test-0123456789"

func fresh(t *testing.T) {
	t.Helper()
	keyring.MockInit()
	t.Setenv(AnthropicEnv, "")
}

func TestSetLookupDelete(t *testing.T) {
	fresh(t)
	if k, src, err := Lookup("venice"); k != "" || src != SourceNone || err != nil {
		t.Fatalf("empty: %v %v %v", k, src, err)
	}
	if err := Set("venice", "  "+key+"\n"); err != nil {
		t.Fatal(err)
	}
	if got, err := keyring.Get("bounty-run-desktop", "venice"); err != nil || got != key {
		t.Fatalf("stored under the wrong name or untrimmed: %v", err)
	}
	k, src, err := Lookup("venice")
	if err != nil || src != SourceKeyring || k.Reveal() != key {
		t.Fatalf("lookup: %v %v", src, err)
	}
	if strings.Contains(fmt.Sprint(k), key) {
		t.Fatal("key printable")
	}
	if k, _, _ := Lookup("openai"); k != "" {
		t.Fatal("accounts are not per provider")
	}
	if err := Delete("venice"); err != nil {
		t.Fatal(err)
	}
	if err := Delete("venice"); err != nil {
		t.Fatalf("deleting a missing key: %v", err)
	}
	if _, src, _ := Lookup("venice"); src != SourceNone {
		t.Fatal("key survived Delete")
	}
}

func TestEnvFallbackIsAnthropicOnly(t *testing.T) {
	fresh(t)
	t.Setenv(AnthropicEnv, "env-key")
	if k, src, err := Lookup("anthropic"); err != nil || src != SourceEnv || k.Reveal() != "env-key" {
		t.Fatalf("%v %v", src, err)
	}
	for _, p := range []string{"venice", "openai", "ollama"} {
		if k, src, _ := Lookup(p); k != "" || src != SourceNone {
			t.Errorf("%s used the Anthropic env key", p)
		}
	}
	_ = Set("anthropic", key)
	if k, src, _ := Lookup("anthropic"); src != SourceKeyring || k.Reveal() != key {
		t.Fatal("the keyring must win over env")
	}
}

func TestRejectsBadInput(t *testing.T) {
	fresh(t)
	for _, bad := range []string{"", "   ", "a b", "a\nb", "a\x00b", strings.Repeat("k", 2049)} {
		err := Set("venice", bad)
		if err == nil {
			t.Errorf("%q accepted", bad)
		} else if len(strings.TrimSpace(bad)) > 1 && strings.Contains(err.Error(), bad) {
			t.Errorf("error echoes the input: %v", err)
		}
	}
	for _, p := range []string{"", "zzz", "../venice"} {
		if Set(p, key) == nil || Delete(p) == nil {
			t.Errorf("provider %q accepted", p)
		}
		if _, _, err := Lookup(p); err == nil {
			t.Errorf("lookup of %q accepted", p)
		}
	}
}

func TestKeyringFailure(t *testing.T) {
	fresh(t)
	keyring.MockInitWithError(errors.New("no secret service for " + key))
	if err := Set("venice", key); err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("set error = %v", err)
	}
	if _, _, err := Lookup("venice"); err == nil {
		t.Fatal("keyring failure reported as no key")
	}
	t.Setenv(AnthropicEnv, "env-key")
	if _, src, err := Lookup("anthropic"); err != nil || src != SourceEnv {
		t.Fatalf("env fallback without a keyring: %v %v", src, err)
	}
}
