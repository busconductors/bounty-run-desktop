package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const maxErrBody = 2048

// openAIClient speaks the OpenAI-compatible chat-completions protocol. It
// serves Venice, Ollama and any other compatible endpoint.
type openAIClient struct {
	endpoint string
	model    string
	key      Secret
	venice   bool
	http     *http.Client
}

func newOpenAIClient(endpoint, model, key string) *openAIClient {
	return &openAIClient{endpoint: endpoint, model: model, key: Secret(key), http: newHTTPClient()}
}

type oaiMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type oaiJSONSchema struct {
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
	Strict bool            `json:"strict"`
}

type oaiRequest struct {
	Model          string       `json:"model"`
	Messages       []oaiMessage `json:"messages"`
	MaxTokens      int          `json:"max_tokens"`
	ResponseFormat struct {
		Type       string        `json:"type"`
		JSONSchema oaiJSONSchema `json:"json_schema"`
	} `json:"response_format"`
	VeniceParameters map[string]any `json:"venice_parameters,omitempty"`
}

type oaiResponse struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
}

func (c *openAIClient) Complete(ctx context.Context, req Request) (json.RawMessage, Usage, error) {
	key := c.key.Reveal()
	fail := func(err error) (json.RawMessage, Usage, error) {
		return nil, Usage{}, scrubError(err, key)
	}
	if !json.Valid(req.Schema) {
		return fail(errors.New("request schema is not valid JSON"))
	}
	model := req.Model
	if model == "" {
		model = c.model
	}
	body := oaiRequest{Model: model, MaxTokens: maxTokensOr(req.MaxTokens)}
	if req.System != "" {
		body.Messages = append(body.Messages, oaiMessage{Role: "system", Content: req.System})
	}
	for _, m := range req.Messages {
		body.Messages = append(body.Messages, oaiMessage{Role: m.Role, Content: m.Content})
	}
	body.ResponseFormat.Type = "json_schema"
	body.ResponseFormat.JSONSchema = oaiJSONSchema{Name: schemaName, Schema: req.Schema, Strict: true}
	if c.venice {
		body.VeniceParameters = map[string]any{"include_venice_system_prompt": false}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fail(err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return fail(err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if key != "" {
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrBody))
		return fail(fmt.Errorf("chat completions: HTTP %d: %s", resp.StatusCode, snippet))
	}
	var out oaiResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return fail(fmt.Errorf("decode response: %w", err))
	}
	if len(out.Choices) == 0 {
		return fail(errors.New("response has no choices"))
	}
	usage := Usage{
		// prompt_tokens includes the cached ones; keep the two disjoint.
		InputTokens:     max(0, out.Usage.PromptTokens-out.Usage.PromptTokensDetails.CachedTokens),
		OutputTokens:    out.Usage.CompletionTokens,
		CacheReadTokens: out.Usage.PromptTokensDetails.CachedTokens,
	}
	content := out.Choices[0].Message.Content
	if !json.Valid([]byte(content)) {
		err := ErrBadOutput
		if out.Choices[0].FinishReason == "length" {
			err = fmt.Errorf("%w: cut off at the output token limit", err)
		}
		// The call was billed all the same.
		return nil, usage, scrubError(err, key)
	}
	return json.RawMessage(content), usage, nil
}
