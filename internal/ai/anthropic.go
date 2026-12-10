package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// anthropicClient forces a single tool whose input schema is the requested
// schema, so the tool input is the structured result. The system prompt and
// the tool definition carry cache_control breakpoints.
type anthropicClient struct {
	client anthropic.Client
	model  string
	key    Secret
}

func newAnthropicClient(endpoint, model, key string) *anthropicClient {
	// The environment is ignored: ANTHROPIC_BASE_URL or ANTHROPIC_AUTH_TOKEN
	// must not redirect the key or add credentials of their own.
	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(key),
		option.WithHTTPClient(newHTTPClient()),
	}
	if endpoint != "" {
		opts = append(opts, option.WithBaseURL(endpoint))
	}
	return &anthropicClient{client: anthropic.NewClient(opts...), model: model, key: Secret(key)}
}

// toolSchema converts a JSON Schema document into the SDK's input schema,
// keeping every keyword the SDK has no dedicated field for.
func toolSchema(raw json.RawMessage) (anthropic.ToolInputSchemaParam, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return anthropic.ToolInputSchemaParam{}, fmt.Errorf("schema must be a JSON object: %w", err)
	}
	var out anthropic.ToolInputSchemaParam
	extra := map[string]any{}
	for k, v := range doc {
		switch k {
		case "type":
		case "properties":
			var props any
			if err := json.Unmarshal(v, &props); err != nil {
				return out, err
			}
			out.Properties = props
		case "required":
			if err := json.Unmarshal(v, &out.Required); err != nil {
				return out, err
			}
		default:
			var x any
			if err := json.Unmarshal(v, &x); err != nil {
				return out, err
			}
			extra[k] = x
		}
	}
	if len(extra) > 0 {
		out.ExtraFields = extra
	}
	return out, nil
}

func (c *anthropicClient) Complete(ctx context.Context, req Request) (json.RawMessage, Usage, error) {
	key := c.key.Reveal()
	fail := func(err error) (json.RawMessage, Usage, error) {
		return nil, Usage{}, scrubError(err, key)
	}
	schema, err := toolSchema(req.Schema)
	if err != nil {
		return fail(err)
	}
	model := req.Model
	if model == "" {
		model = c.model
	}
	tool := anthropic.ToolParam{
		Name:         schemaName,
		Description:  anthropic.String("Return the final structured result."),
		InputSchema:  schema,
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
	}
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: int64(maxTokensOr(req.MaxTokens)),
		Tools:     []anthropic.ToolUnionParam{{OfTool: &tool}},
		ToolChoice: anthropic.ToolChoiceUnionParam{
			OfTool: &anthropic.ToolChoiceToolParam{Name: schemaName},
		},
	}
	if req.System != "" {
		params.System = []anthropic.TextBlockParam{{
			Text:         req.System,
			CacheControl: anthropic.NewCacheControlEphemeralParam(),
		}}
	}
	for _, m := range req.Messages {
		block := anthropic.NewTextBlock(m.Content)
		if m.Role == "assistant" {
			params.Messages = append(params.Messages, anthropic.NewAssistantMessage(block))
		} else {
			params.Messages = append(params.Messages, anthropic.NewUserMessage(block))
		}
	}
	msg, err := c.client.Messages.New(ctx, params)
	if err != nil {
		return fail(err)
	}
	usage := Usage{
		InputTokens:      int(msg.Usage.InputTokens),
		OutputTokens:     int(msg.Usage.OutputTokens),
		CacheReadTokens:  int(msg.Usage.CacheReadInputTokens),
		CacheWriteTokens: int(msg.Usage.CacheCreationInputTokens),
	}
	for _, b := range msg.Content {
		if b.Type == "tool_use" && b.Name == schemaName {
			return append(json.RawMessage(nil), b.Input...), usage, nil
		}
	}
	return nil, usage, errors.New("ai: response contained no structured result")
}
