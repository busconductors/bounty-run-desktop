package services

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/busconductors/bounty-run-desktop/internal/settings"
)

const testKey = "sk-bridge-9876543210"

func aiFixture(t *testing.T, configure func(*settings.AI)) (*AI, string) {
	t.Helper()
	keyring.MockInit()
	t.Setenv("ANTHROPIC_API_KEY", "")
	root := t.TempDir()
	store, err := settings.Open(filepath.Join(root, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := store.Get()
	if configure != nil {
		configure(&s.AI)
	}
	if _, err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	return &AI{store: store, runDir: func(dir string) (string, error) { return dir, nil }}, root
}

func noKeyOnDisk(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if strings.Contains(string(b), testKey) {
			t.Errorf("%s contains the key", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAIKeyLifecycle(t *testing.T) {
	svc, root := aiFixture(t, nil)
	info := svc.KeyStatus("venice")
	if info.Source != "none" || !info.KeyRequired || info.KeyringError != "" ||
		info.Notice != "Private mode - contractual no-retention, runs on partner GPUs" ||
		info.Endpoint != "https://api.venice.ai/api/v1" || info.Model.Prose != "deepseek-v4-1-flash-1017" {
		t.Fatalf("info = %+v", info)
	}
	info, err := svc.SetKey("venice", testKey)
	if err != nil || info.Source != "keyring" {
		t.Fatalf("set: %+v %v", info, err)
	}
	if strings.Contains(string(payload(t, svc.store.Get())), testKey) {
		t.Fatal("settings carry the key")
	}
	if _, err := svc.store.Save(svc.store.Get()); err != nil {
		t.Fatal(err)
	}
	noKeyOnDisk(t, root)
	if info, err = svc.ClearKey("venice"); err != nil || info.Source != "none" {
		t.Fatalf("clear: %+v %v", info, err)
	}
	if _, err := svc.SetKey("zzz", testKey); err == nil || strings.Contains(err.Error(), testKey) {
		t.Fatalf("unknown provider: %v", err)
	}
}

func TestAIKeyStatusReportsKeyringFailure(t *testing.T) {
	svc, _ := aiFixture(t, nil)
	keyring.MockInitWithError(io.ErrUnexpectedEOF)
	info := svc.KeyStatus("venice")
	if info.Source != "none" || info.KeyringError == "" || info.Notice == "" {
		t.Fatalf("info = %+v", info)
	}
}

func fakeModel(t *testing.T, status int, resp string) (*httptest.Server, *http.Header) {
	t.Helper()
	header := &http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*header = r.Header.Clone()
		w.WriteHeader(status)
		_, _ = io.WriteString(w, resp)
	}))
	t.Cleanup(srv.Close)
	return srv, header
}

func TestAIConnectionTest(t *testing.T) {
	srv, header := fakeModel(t, 200, `{"choices":[{"message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":9,"completion_tokens":4}}`)
	svc, root := aiFixture(t, func(a *settings.AI) {
		a.Provider, a.Endpoint, a.Model = "openai", srv.URL, settings.AIModels{Prose: "local-model"}
	})
	if _, err := svc.SetKey("openai", testKey); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Test(context.Background())
	if err != nil || got.Model != "local-model" || got.Provider != "openai" || got.InputTokens != 9 || got.OutputTokens != 4 {
		t.Fatalf("test = %+v %v", got, err)
	}
	if header.Get("Authorization") != "Bearer "+testKey {
		t.Fatal("stored key not used")
	}
	noKeyOnDisk(t, root)
}

func TestAIConnectionTestErrorsCarryNoKey(t *testing.T) {
	srv, _ := fakeModel(t, 401, `{"error":"bad key `+testKey+`"}`)
	svc, _ := aiFixture(t, func(a *settings.AI) {
		a.Provider, a.Endpoint, a.Model = "openai", srv.URL, settings.AIModels{Prose: "m"}
	})
	if _, err := svc.SetKey("openai", testKey); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Test(context.Background())
	if err == nil || strings.Contains(err.Error(), testKey) || strings.Contains(string(marshalError(err)), testKey) {
		t.Fatalf("err = %v", err)
	}
}

func TestAIConnectionTestNeedsAKey(t *testing.T) {
	svc, _ := aiFixture(t, nil) // venice, no key
	if _, err := svc.Test(context.Background()); err == nil {
		t.Fatal("want an error without a key")
	}
}

func TestAIConsent(t *testing.T) {
	svc, root := aiFixture(t, func(a *settings.AI) { a.Enabled, a.SendBodies = true, true })
	redacted, raw := filepath.Join(root, "redacted"), filepath.Join(root, "raw")
	for dir, flag := range map[string]string{redacted: "false", raw: "true"} {
		_ = os.MkdirAll(dir, 0o700)
		_ = os.WriteFile(filepath.Join(dir, "run.json"), []byte(`{"flags":{"evidence_unredacted":`+flag+`}}`), 0o600)
	}
	got, err := svc.Consent(redacted)
	if err != nil || got.Allowed || !got.Enabled || got.BodiesAllowed || got.Provider != "venice" || got.Notice == "" {
		t.Fatalf("default = %+v %v", got, err)
	}
	if got, err = svc.SetConsent(redacted, true); err != nil || !got.Allowed || !got.BodiesAllowed || got.Unredacted {
		t.Fatalf("allowed = %+v %v", got, err)
	}
	if got, err = svc.SetConsent(raw, true); err != nil || !got.Allowed || got.BodiesAllowed || !got.Unredacted {
		t.Fatalf("unredacted = %+v %v", got, err)
	}
	bad := &AI{store: svc.store, runDir: func(string) (string, error) { return "", os.ErrNotExist }}
	if _, err := bad.SetConsent(root, true); err == nil {
		t.Fatal("a dir outside the outputs root was accepted")
	}
}
