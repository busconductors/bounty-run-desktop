package features

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
)

// fakeVenice answers chat completions with reply and records each request body.
type fakeVenice struct {
	mu     sync.Mutex
	bodies []string
	reply  string
	status int
	url    string
	// answer, when set, replies from the request's messages instead of reply.
	answer func(prompt string) string
	// tokens, when set, is the completion usage reported.
	tokens int
}

func newFakeVenice(t *testing.T, reply string) *fakeVenice {
	t.Helper()
	f := &fakeVenice{reply: reply, status: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.bodies = append(f.bodies, string(b))
		w.WriteHeader(f.status)
		reply := f.reply
		if f.answer != nil {
			reply = f.answer(messagesOf(b))
		}
		out, _ := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": reply}}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": max(5, f.tokens)},
		})
		_, _ = w.Write(out)
	}))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

func (f *fakeVenice) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.bodies)
}

// messagesOf joins the message texts of a request body.
func messagesOf(body []byte) string {
	var req struct {
		Messages []struct{ Content string }
	}
	_ = json.Unmarshal(body, &req)
	all := ""
	for _, m := range req.Messages {
		all += m.Content + "\n"
	}
	return all
}

// prompt returns the text of every message of the last request.
func (f *fakeVenice) prompt(t *testing.T) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var req struct {
		Messages []struct{ Content string }
	}
	if len(f.bodies) == 0 {
		t.Fatal("no request was made")
	}
	if err := json.Unmarshal([]byte(f.bodies[len(f.bodies)-1]), &req); err != nil {
		t.Fatal(err)
	}
	all := ""
	for _, m := range req.Messages {
		all += m.Content + "\n"
	}
	return all
}

func (f *fakeVenice) env(runDir string) Env {
	return Env{
		RunDir: runDir, Policy: ai.Policy{Enabled: true}, Provider: ai.ProviderVenice, Model: ai.DefaultModel,
		CapTokens: 200_000,
		Client: func() (ai.Provider, error) {
			return ai.New(ai.Config{Provider: ai.ProviderVenice, Endpoint: f.url}, "test-key")
		},
	}
}

// consentedRun makes a run directory with AI allowed and the given files.
func consentedRun(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := ai.WriteConsent(dir, true); err != nil {
		t.Fatal(err)
	}
	return dir
}
