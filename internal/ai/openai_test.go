package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const oaiOK = `{"choices":[{"message":{"role":"assistant","content":"{\"verdict\":\"ok\"}"}}],"usage":{"prompt_tokens":12,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":3}}}`

func testReq() Request {
	return Request{System: "be terse", Messages: []Message{{Role: "user", Content: "hi"}}, Schema: testSchema, MaxTokens: 100}
}

func TestOpenAIRoundTrip(t *testing.T) {
	srv, c := fakeServer(t, 200, oaiOK)
	p, err := New(Config{Provider: "openai", Endpoint: srv.URL + "/v1", Model: "m1"}, "sk-key")
	if err != nil {
		t.Fatal(err)
	}
	raw, u, err := p.Complete(context.Background(), testReq())
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"verdict":"ok"}` {
		t.Fatalf("raw=%s", raw)
	}
	if u.InputTokens != 9 || u.OutputTokens != 5 || u.CacheReadTokens != 3 {
		t.Fatalf("usage=%+v", u)
	}
	if c.path != "/v1/chat/completions" {
		t.Fatalf("path=%s", c.path)
	}
	if c.header.Get("Authorization") != "Bearer sk-key" {
		t.Fatalf("auth=%q", c.header.Get("Authorization"))
	}
	body := decode(t, c.body)
	if body["model"] != "m1" || body["max_tokens"].(float64) != 100 {
		t.Fatalf("body=%v", body)
	}
	rf := body["response_format"].(map[string]any)
	js := rf["json_schema"].(map[string]any)
	if rf["type"] != "json_schema" || js["strict"] != true || js["name"] == "" {
		t.Fatalf("response_format=%v", rf)
	}
	if _, ok := js["schema"].(map[string]any)["properties"]; !ok {
		t.Fatalf("schema missing: %v", js)
	}
	msgs := body["messages"].([]any)
	if len(msgs) != 2 || msgs[0].(map[string]any)["role"] != "system" {
		t.Fatalf("msgs=%v", msgs)
	}
	if _, ok := body["venice_parameters"]; ok {
		t.Fatal("generic openai must not send venice_parameters")
	}
}

func TestOpenAIOllamaNoAuthHeader(t *testing.T) {
	srv, c := fakeServer(t, 200, oaiOK)
	p, err := New(Config{Provider: "ollama", Endpoint: srv.URL + "/v1", Model: "llama"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Complete(context.Background(), testReq()); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.header["Authorization"]; ok {
		t.Fatalf("Authorization sent: %v", c.header)
	}
}

func TestOpenAIVeniceTagsRequest(t *testing.T) {
	srv, c := fakeServer(t, 200, oaiOK)
	p, err := New(Config{Endpoint: srv.URL}, "k")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Complete(context.Background(), testReq()); err != nil {
		t.Fatal(err)
	}
	body := decode(t, c.body)
	if body["model"] != DefaultModel {
		t.Fatalf("model=%v", body["model"])
	}
	vp := body["venice_parameters"].(map[string]any)
	if vp["include_venice_system_prompt"] != false {
		t.Fatalf("vp=%v", vp)
	}
}

func TestOpenAIErrorScrubsKey(t *testing.T) {
	const key = "sk-very-secret-key-123"
	srv, _ := fakeServer(t, 401, `{"error":"bad auth: Bearer `+key+`"}`)
	p, _ := New(Config{Provider: "openai", Endpoint: srv.URL, Model: "m"}, key)
	_, _, err := p.Complete(context.Background(), testReq())
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), key) {
		t.Fatalf("key leaked: %v", err)
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("status missing: %v", err)
	}
}

func TestOpenAITransportErrorScrubsKey(t *testing.T) {
	const key = "sk-very-secret-key-123"
	// key embedded in URL userinfo-style path to prove url.Error scrubbing
	p, _ := New(Config{Provider: "openai", Endpoint: "http://127.0.0.1:1/" + key, Model: "m"}, key)
	_, _, err := p.Complete(context.Background(), testReq())
	if err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("err=%v", err)
	}
}

func TestOpenAIBadContent(t *testing.T) {
	srv, _ := fakeServer(t, 200, `{"choices":[{"message":{"content":"not json"}}]}`)
	p, _ := New(Config{Provider: "openai", Endpoint: srv.URL, Model: "m"}, "")
	if _, _, err := p.Complete(context.Background(), testReq()); err == nil {
		t.Fatal("expected error")
	}
	srv2, _ := fakeServer(t, 200, `{"choices":[]}`)
	p2, _ := New(Config{Provider: "openai", Endpoint: srv2.URL, Model: "m"}, "")
	if _, _, err := p2.Complete(context.Background(), testReq()); err == nil {
		t.Fatal("expected error for no choices")
	}
}

func TestProxyEnvIgnored(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")
	srv, _ := fakeServer(t, 200, oaiOK)
	p, _ := New(Config{Provider: "openai", Endpoint: srv.URL, Model: "m"}, "")
	if _, _, err := p.Complete(context.Background(), testReq()); err != nil {
		t.Fatalf("proxy env used: %v", err)
	}
}

// A reply cut off at max_tokens is reported as such, and what it cost is still
// accounted for.
func TestOpenAITruncatedContent(t *testing.T) {
	srv, _ := fakeServer(t, 200, `{"choices":[{"finish_reason":"length","message":{"content":"{\"verdict\":\"o"}}],"usage":{"prompt_tokens":12,"completion_tokens":100}}`)
	p, _ := New(Config{Provider: "openai", Endpoint: srv.URL, Model: "m"}, "")
	_, u, err := p.Complete(context.Background(), testReq())
	if !errors.Is(err, ErrBadOutput) || !strings.Contains(err.Error(), "token limit") {
		t.Fatalf("err=%v", err)
	}
	if u.InputTokens != 12 || u.OutputTokens != 100 {
		t.Fatalf("usage=%+v", u)
	}
}
