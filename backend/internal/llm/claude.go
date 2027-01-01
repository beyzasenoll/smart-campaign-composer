package llm

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

const (
	// DefaultModel answers unless CLAUDE_MODEL names another one. See D-18 in DECISIONS.md.
	DefaultModel = "claude-sonnet-5-6"

	// Effort says how much Claude thinks before it answers.
	Effort = anthropic.OutputConfigEffortMedium

	// MaxTries is how often one request is sent at most, if Anthropic is busy or can't be reached.
	MaxTries = 3

	// An answer needs a few hundred tokens. The rest is for thinking.
	maxTokens = 8000
)

//go:embed audience.md
var audienceInstructions string

// Claude is the real model. Every request costs money and sends the brief to Anthropic.
type Claude struct {
	// OnReply learns about every finished answer, for the evals. It can be nil.
	OnReply func(Reply)

	client anthropic.Client
	model  string
	logger *slog.Logger
}

// Reply is one answer of Claude, and what it used.
type Reply struct {
	Answer       string
	StopReason   string
	InputTokens  int64
	OutputTokens int64
}

// NewClaude returns a client for the model. The options are for tests.
func NewClaude(key, model string, logger *slog.Logger, options ...option.RequestOption) *Claude {
	c := &Claude{model: model, logger: logger}
	c.client = anthropic.NewClient(append([]option.RequestOption{
		// Only our own settings count. The SDK would also read a key, an address and more by itself.
		option.WithoutEnvironmentDefaults(),
		option.WithoutOpenTelemetry(),
		option.WithAPIKey(key),
		option.WithMaxRetries(MaxTries - 1),
		option.WithMiddleware(c.logFailure),
	}, options...)...)
	return c
}

// ProposeAudience implements segment.Model. Claude gets our instructions, the brief and the cities.
func (c *Claude) ProposeAudience(ctx context.Context, request segment.Request) ([]byte, error) {
	type rejection struct {
		Answer string `json:"answer"`
		Reason string `json:"reason"`
	}
	input := struct {
		Brief    string     `json:"brief"`
		Cities   []string   `json:"cities"`
		Rejected *rejection `json:"rejected,omitzero"`
	}{Brief: request.Brief, Cities: request.Cities}
	if r := request.Rejected; r != nil {
		input.Rejected = &rejection{string(r.Answer), r.Reason}
	}
	return c.ask(ctx, audienceInstructions, input, segment.AnswerSchema(request.Cities))
}

// AudiencePromptVersion changes whenever our instructions or the schema change.
func AudiencePromptVersion() (string, error) {
	schema, err := json.Marshal(segment.AnswerSchema(nil), json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("write the schema: %w", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(audienceInstructions), schema...)))[:8], nil
}

// ask sends the input as JSON. In JSON, no text can end its own value, so the brief can't pretend to be
// anything else.
func (c *Claude) ask(ctx context.Context, instructions string, input any, schema map[string]any) ([]byte, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return nil, errors.New("write the request to Claude") // the original error could quote the brief
	}
	message, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     anthropic.Model(c.model),
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: instructions}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(string(data)))},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: Effort,
			Format: anthropic.JSONOutputFormatParam{Schema: schema},
		},
	})
	if err != nil {
		c.logUnreadable(ctx, err)
		return nil, err
	}

	text := lastText(message)
	if c.OnReply != nil {
		c.OnReply(Reply{text, string(message.StopReason), message.Usage.InputTokens, message.Usage.OutputTokens})
	}
	switch message.StopReason {
	case anthropic.StopReasonEndTurn:
		if text == "" {
			return nil, &segment.Rejection{Reason: "the answer was empty"}
		}
		return []byte(text), nil
	case anthropic.StopReasonRefusal:
		return nil, segment.ErrRefused
	case anthropic.StopReasonMaxTokens:
		rejection := &segment.Rejection{Reason: "the answer was too long and was cut off"}
		if text != "" {
			rejection.Answer = []byte(text)
		}
		return nil, rejection
	case anthropic.StopReasonSchemaEnforcementFailed:
		return nil, &segment.Rejection{Reason: "the answer didn't follow the schema"}
	default:
		return nil, &segment.Rejection{Reason: "the answer wasn't finished"}
	}
}

// lastText returns the text that contains the JSON. Claude's thinking comes before it.
func lastText(message *anthropic.Message) string {
	var text string
	for _, block := range message.Content {
		if b, ok := block.AsAny().(anthropic.TextBlock); ok {
			text = b.Text
		}
	}
	return text
}

// logFailure logs every failed try, also those that are repeated. Otherwise nobody would learn why an
// answer took too long. The original error can contain the address, the brief or the key, so it isn't
// logged.
func (c *Claude) logFailure(r *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	response, err := next(r)
	switch {
	case err != nil && r.Context().Err() != nil:
		// Too late, or the marketer has left. The caller knows which.
	case err != nil:
		c.logger.Warn("request to Claude failed", "reason", "no connection")
	case response.StatusCode >= http.StatusBadRequest:
		c.logger.Warn("request to Claude failed", "reason", failureReason(response.StatusCode),
			"status", response.StatusCode, "request_id", response.Header.Get("Request-Id"))
	}
	return response, err
}

// logUnreadable logs what logFailure can't see: an answer that looked fine, but broke off or isn't JSON.
func (c *Claude) logUnreadable(ctx context.Context, err error) {
	_, answered := errors.AsType[*anthropic.Error](err)
	_, notConnected := errors.AsType[*url.Error](err)
	if !answered && !notConnected && ctx.Err() == nil {
		c.logger.Warn("request to Claude failed", "reason", "the answer can't be read")
	}
}

// failureReason says what a status code means, so that nobody has to look it up.
func failureReason(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "the API key isn't accepted"
	case http.StatusPaymentRequired:
		return "billing problem"
	case http.StatusForbidden:
		return "the API key isn't allowed to do this"
	case http.StatusNotFound:
		return "the model is unknown, or this account can't use it"
	case http.StatusTooManyRequests:
		return "too many requests, or the spending limit is reached"
	case 529: // has no name in net/http
		return "Anthropic is overloaded"
	}
	if status >= http.StatusInternalServerError {
		return "Anthropic has a problem"
	}
	return "the request isn't accepted"
}
