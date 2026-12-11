// Package secrets keeps model API keys in the OS keyring. A key is never
// written to disk by this app, put in argv or included in an error. The
// package has no Wails dependency.
package secrets

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/zalando/go-keyring"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
)

const (
	// Service is the keyring service name; the account is the provider id.
	Service = "bounty-run-desktop"
	// AnthropicEnv is the fallback for the Anthropic key, and only that one.
	AnthropicEnv = "ANTHROPIC_API_KEY"

	maxKeyLen = 2048
)

// Source says where a key came from.
type Source string

// Key sources.
const (
	SourceNone    Source = "none"
	SourceKeyring Source = "keyring"
	SourceEnv     Source = "env"
)

func checkProvider(provider string) error {
	if _, ok := ai.PresetFor(provider); !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	return nil
}

// failure describes a keyring error with key removed from its text.
func failure(op string, err error, key string) error {
	msg := err.Error()
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "[redacted]")
	}
	return fmt.Errorf("keyring %s: %s", op, msg)
}

// Set stores the key of a provider.
func Set(provider, key string) error {
	if err := checkProvider(provider); err != nil {
		return err
	}
	key = strings.TrimSpace(key)
	bad := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }
	if key == "" || len(key) > maxKeyLen || strings.IndexFunc(key, bad) >= 0 {
		return errors.New("an API key is a single word without spaces or control characters")
	}
	if err := keyring.Set(Service, provider, key); err != nil {
		return failure("write", err, key)
	}
	return nil
}

// Delete removes the stored key; a missing key is not an error.
func Delete(provider string) error {
	if err := checkProvider(provider); err != nil {
		return err
	}
	if err := keyring.Delete(Service, provider); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return failure("delete", err, "")
	}
	return nil
}

// Lookup returns the provider's key from the keyring, or for Anthropic from
// the environment. No key at all is SourceNone and no error.
func Lookup(provider string) (ai.Secret, Source, error) {
	if err := checkProvider(provider); err != nil {
		return "", SourceNone, err
	}
	key, err := keyring.Get(Service, provider)
	if err == nil && key != "" {
		return ai.Secret(key), SourceKeyring, nil
	}
	if provider == ai.ProviderAnthropic {
		if env := strings.TrimSpace(os.Getenv(AnthropicEnv)); env != "" {
			return ai.Secret(env), SourceEnv, nil
		}
	}
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return "", SourceNone, failure("read", err, "")
	}
	return "", SourceNone, nil
}
