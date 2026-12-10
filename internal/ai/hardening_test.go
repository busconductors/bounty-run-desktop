package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The SDK's environment autoload must not redirect or add credentials.
func TestAnthropicIgnoresEnvironment(t *testing.T) {
	var strayHit bool
	stray := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		strayHit = true
		w.WriteHeader(http.StatusTeapot)
	}))
	defer stray.Close()
	t.Setenv("ANTHROPIC_BASE_URL", stray.URL)
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "env-token")

	c := newAnthropicClient("", "m", "k")
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // nothing may reach the real API either
	_, _, _ = c.Complete(ctx, testReq())
	if strayHit {
		t.Fatal("ANTHROPIC_BASE_URL honoured")
	}

	srv, got := fakeServer(t, 500, `{}`)
	_, _, _ = newAnthropicClient(srv.URL, "m", "k").Complete(context.Background(), testReq())
	if auth := got.header.Get("Authorization"); auth != "" {
		t.Fatalf("environment token sent: %q", auth)
	}
}

// A redirect must not carry the key to another host.
func TestHTTPClientDoesNotFollowRedirects(t *testing.T) {
	var followed bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	defer target.Close()
	srv := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
	defer srv.Close()
	resp, err := newHTTPClient().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if followed || resp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("followed=%v status=%d", followed, resp.StatusCode)
	}
}

// InputTokens excludes cached tokens for every provider, so they sum.
func TestOpenAIUsageDoesNotDoubleCountCache(t *testing.T) {
	srv, _ := fakeServer(t, 200, oaiOK)
	_, u, err := newOpenAIClient(srv.URL, "m", "k").Complete(context.Background(), testReq())
	if err != nil {
		t.Fatal(err)
	}
	if u.InputTokens != 9 || u.CacheReadTokens != 3 || u.OutputTokens != 5 {
		t.Fatalf("usage = %+v", u)
	}
}
