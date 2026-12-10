package ai

import (
	"context"
	"strings"
	"testing"
)

const anthOK = `{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu_1","name":"result","input":{"verdict":"ok"}}],"usage":{"input_tokens":20,"output_tokens":7,"cache_read_input_tokens":4,"cache_creation_input_tokens":9}}`

func TestAnthropicRoundTrip(t *testing.T) {
	srv, c := fakeServer(t, 200, anthOK)
	p, err := New(Config{Provider: "anthropic", Endpoint: srv.URL}, "sk-ant-key")
	if err != nil {
		t.Fatal(err)
	}
	raw, u, err := p.Complete(context.Background(), testReq())
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(raw), " ", "") != `{"verdict":"ok"}` {
		t.Fatalf("raw=%s", raw)
	}
	if u.InputTokens != 20 || u.OutputTokens != 7 || u.CacheReadTokens != 4 || u.CacheWriteTokens != 9 {
		t.Fatalf("usage=%+v", u)
	}
	if c.header.Get("X-Api-Key") != "sk-ant-key" {
		t.Fatalf("headers=%v", c.header)
	}
	body := decode(t, c.body)
	if body["model"] != ModelProse {
		t.Fatalf("model=%v", body["model"])
	}
	sys := body["system"].([]any)
	last := sys[len(sys)-1].(map[string]any)
	if cc, _ := last["cache_control"].(map[string]any); cc["type"] != "ephemeral" {
		t.Fatalf("system cache_control missing: %v", last)
	}
	tools := body["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools=%v", tools)
	}
	tool := tools[0].(map[string]any)
	if cc, _ := tool["cache_control"].(map[string]any); cc["type"] != "ephemeral" {
		t.Fatalf("tool cache_control missing: %v", tool)
	}
	is := tool["input_schema"].(map[string]any)
	if is["type"] != "object" || is["properties"] == nil || is["additionalProperties"] != false {
		t.Fatalf("input_schema=%v", is)
	}
	tc := body["tool_choice"].(map[string]any)
	if tc["type"] != "tool" || tc["name"] != tool["name"] {
		t.Fatalf("tool_choice=%v", tc)
	}
}

func TestAnthropicErrorScrubsKey(t *testing.T) {
	const key = "sk-ant-very-secret-999"
	srv, _ := fakeServer(t, 401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key `+key+`"}}`)
	p, _ := New(Config{Provider: "anthropic", Endpoint: srv.URL}, key)
	_, _, err := p.Complete(context.Background(), testReq())
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), key) {
		t.Fatalf("key leaked: %v", err)
	}
}

func TestAnthropicNoToolUse(t *testing.T) {
	srv, _ := fakeServer(t, 200, `{"id":"m","type":"message","role":"assistant","model":"x","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":1,"output_tokens":1}}`)
	p, _ := New(Config{Provider: "anthropic", Endpoint: srv.URL}, "k")
	if _, _, err := p.Complete(context.Background(), testReq()); err == nil {
		t.Fatal("expected error")
	}
}

func TestAnthropicProxyEnvIgnored(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")
	srv, _ := fakeServer(t, 200, anthOK)
	p, _ := New(Config{Provider: "anthropic", Endpoint: srv.URL}, "k")
	if _, _, err := p.Complete(context.Background(), testReq()); err != nil {
		t.Fatalf("proxy env used: %v", err)
	}
}
