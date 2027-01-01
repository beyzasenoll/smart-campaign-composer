package llm

import (
	"cmp"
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

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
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

var (
	//go:embed audience.md
	audienceInstructions string

	//go:embed draft.md
	draftInstructions string
)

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
	params, err := c.params(audienceInstructions, segment.AnswerSchema(request.Cities), struct {
		Brief    string     `json:"brief"`
		Cities   []string   `json:"cities"`
		Rejected *rejection `json:"rejected,omitzero"`
	}{request.Brief, request.Cities, newRejection(request.Rejected)})
	if err != nil {
		return nil, err
	}
	message, err := c.client.Messages.New(ctx, params)
	if err != nil {
		c.logUnreadable(ctx, err)
		return nil, err
	}
	return c.finish(message)
}

// WriteDraft implements content.Model. Claude gets only our instructions and the brief.
func (c *Claude) WriteDraft(ctx context.Context, request content.Request, onPiece func(string)) ([]byte, error) {
	params, err := c.params(draftInstructions, content.DraftSchema(), struct {
		Brief    string     `json:"brief"`
		Rejected *rejection `json:"rejected,omitzero"`
	}{request.Brief, newRejection(request.Rejected)})
	if err != nil {
		return nil, err
	}
	var response *http.Response
	stream := c.client.Messages.NewStreaming(ctx, params, option.WithResponseInto(&response))
	defer stream.Close()
	if err := stream.Err(); err != nil {
		return nil, err // logFailure has logged it
	}

	var message anthropic.Message
	for stream.Next() {
		event := stream.Current()
		if err := message.Accumulate(event); err != nil {
			c.logBrokenOff(ctx, response)
			return nil, err
		}
		if delta, ok := event.AsAny().(anthropic.ContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(anthropic.TextDelta); ok {
				onPiece(text.Text)
			}
		}
	}
	// A complete answer always says why it ended.
	if err := stream.Err(); err != nil || message.StopReason == "" {
		c.logBrokenOff(ctx, response)
		return nil, cmp.Or(err, errBrokenOff)
	}
	return c.finish(&message)
}

var errBrokenOff = errors.New("Claude's answer broke off")

// rejection is a segment.Rejection as Claude sees it.
type rejection struct {
	Answer string `json:"answer"`
	Reason string `json:"reason"`
}

func newRejection(r *segment.Rejection) *rejection {
	if r == nil {
		return nil
	}
	return &rejection{string(r.Answer), r.Reason}
}

// AudiencePromptVersion changes whenever our instructions or the schema for audiences change.
func AudiencePromptVersion() (string, error) {
	return promptVersion(audienceInstructions, segment.AnswerSchema(nil))
}

// DraftPromptVersion is the same for drafts.
func DraftPromptVersion() (string, error) {
	return promptVersion(draftInstructions, content.DraftSchema())
}

func promptVersion(instructions string, schema map[string]any) (string, error) {
	data, err := json.Marshal(schema, json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("write the schema: %w", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(instructions), data...)))[:8], nil
}

// params returns a request with the input as JSON. In JSON, no text can end its own value, so the brief can't
// pretend to be anything else.
func (c *Claude) params(instructions string, schema map[string]any, input any) (anthropic.MessageNewParams, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return anthropic.MessageNewParams{}, errors.New("write the request to Claude") // the original error could quote the brief
	}
	return anthropic.MessageNewParams{
		Model:     anthropic.Model(c.model),
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: instructions}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(string(data)))},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: Effort,
			Format: anthropic.JSONOutputFormatParam{Schema: schema},
		},
	}, nil
}

// finish returns the JSON in a complete message, or says why there is none.
func (c *Claude) finish(message *anthropic.Message) ([]byte, error) {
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
		if block.Type == "text" {
			text = block.Text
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

// logBrokenOff logs a problem after the answer has started. Claude isn't asked again then, because the marketer
// has already seen a part of it.
func (c *Claude) logBrokenOff(ctx context.Context, response *http.Response) {
	if ctx.Err() == nil { // otherwise it was too late, or the marketer has left
		c.logger.Warn("request to Claude failed", "reason", "the answer broke off", "request_id", response.Header.Get("Request-Id"))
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
