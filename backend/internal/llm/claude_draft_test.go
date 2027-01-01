package llm_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

const draftAnswer = `{"sms":"Hi {{first_name}}","subject":"News","body":"Hello"}`

// events is an answer that arrives in pieces, as Claude sends it. An empty stop reason means that the connection
// ends too early.
func events(stopReason string, pieces ...string) string {
	var b strings.Builder
	write := func(kind string, values map[string]any) {
		values["type"] = kind
		data, err := json.Marshal(values)
		if err != nil {
			panic(err)
		}
		b.WriteString("event: " + kind + "\ndata: " + string(data) + "\n\n")
	}
	write("message_start", map[string]any{"message": map[string]any{
		"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-sonnet-5-6", "content": []any{},
		"stop_reason": nil, "usage": map[string]any{"input_tokens": 1200, "output_tokens": 1},
	}})
	write("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "thinking", "thinking": "", "signature": ""}})
	write("ping", map[string]any{})
	write("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "signature_delta", "signature": "x"}})
	write("content_block_stop", map[string]any{"index": 0})
	if len(pieces) > 0 {
		write("content_block_start", map[string]any{"index": 1, "content_block": map[string]any{"type": "text", "text": ""}})
		for _, piece := range pieces {
			write("content_block_delta", map[string]any{"index": 1, "delta": map[string]any{"type": "text_delta", "text": piece}})
		}
		write("content_block_stop", map[string]any{"index": 1})
	}
	if stopReason != "" {
		write("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stopReason}, "usage": map[string]any{"output_tokens": 340}})
		write("message_stop", map[string]any{})
	}
	return b.String()
}

// stream answers with the text, and then with the error if there is one.
func stream(text string, err error) func() (*http.Response, error) {
	return func() (*http.Response, error) {
		var body io.Reader = strings.NewReader(text)
		if err != nil {
			body = io.MultiReader(body, errorReader{err})
		}
		header := http.Header{"Content-Type": {"text/event-stream"}, "Request-Id": {"req_123"}}
		return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(body)}, nil
	}
}

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }

func TestClaudeWritesDraft(t *testing.T) {
	t.Parallel()

	pieces := []string{`{"sms":"Hi {{first`, `_name}}","subject":"News",`, `"body":"Hello"}`}
	api := &fakeAnthropic{replies: []func() (*http.Response, error){stream(events("end_turn", pieces...), nil)}}
	model, log := api.claude(llm.DefaultModel)
	var replies []llm.Reply
	model.OnReply = func(r llm.Reply) { replies = append(replies, r) }
	var got []string
	data, err := model.WriteDraft(t.Context(), content.Request{Brief: "Remind shoppers"}, func(piece string) { got = append(got, piece) })
	if err != nil || string(data) != draftAnswer {
		t.Fatalf("WriteDraft = %s, %v, want %s", data, err, draftAnswer)
	}
	if !slices.Equal(got, pieces) {
		t.Errorf("pieces = %q, want %q", got, pieces)
	}
	if want := []llm.Reply{{Answer: draftAnswer, StopReason: "end_turn", InputTokens: 1200, OutputTokens: 340}}; !slices.Equal(replies, want) {
		t.Errorf("replies = %+v, want %+v", replies, want)
	}
	if log.Len() > 0 {
		t.Errorf("log = %q, want nothing", log)
	}

	sent := api.onlyRequest(t)
	if got := userMessage(t, sent); !reflect.DeepEqual(got, map[string]any{"brief": "Remind shoppers"}) {
		t.Errorf("message = %v, want only the brief", got)
	}
	// Claude writes the texts in this order.
	if !strings.Contains(sent.body, `"properties":{"sms":{"type":"string"},"subject":{"type":"string"},"body":{"type":"string"}}`) {
		t.Errorf("request = %s, want the texts in the right order", sent.body)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(sent.body), &body); err != nil {
		t.Fatal(err)
	}
	if body["stream"] != true || body["tools"] != nil {
		t.Errorf("stream = %v and tools = %v, want a stream without tools", body["stream"], body["tools"])
	}
}

func TestClaudeCorrectsDraft(t *testing.T) {
	t.Parallel()

	api := &fakeAnthropic{replies: []func() (*http.Response, error){stream(events("end_turn", draftAnswer), nil)}}
	model, _ := api.claude(llm.DefaultModel)
	rejected := &segment.Rejection{Answer: []byte(`{"sms":""}`), Reason: "sms is empty"}
	if _, err := model.WriteDraft(t.Context(), content.Request{Brief: "Remind shoppers", Rejected: rejected}, func(string) {}); err != nil {
		t.Fatalf("WriteDraft: %v", err)
	}
	want := map[string]any{"brief": "Remind shoppers", "rejected": map[string]any{"answer": `{"sms":""}`, "reason": "sms is empty"}}
	if got := userMessage(t, api.onlyRequest(t)); !reflect.DeepEqual(got, want) {
		t.Errorf("message = %v, want %v", got, want)
	}
}

func TestClaudeDraftStopReasons(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		answer  string
		wantErr error
	}{
		{"refused", events("refusal"), segment.ErrRefused},
		{"refused halfway", events("refusal", `{"sms":"Hi`), segment.ErrRefused},
		{"cut off", events("max_tokens", `{"sms":"Hi`), &segment.Rejection{Answer: []byte(`{"sms":"Hi`), Reason: "the answer was too long and was cut off"}},
		{"doesn't follow the schema", events("schema_enforcement_failed", `{"sms":1`), &segment.Rejection{Reason: "the answer didn't follow the schema"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			api := &fakeAnthropic{replies: []func() (*http.Response, error){stream(tt.answer, nil)}}
			model, _ := api.claude(llm.DefaultModel)
			got, err := model.WriteDraft(t.Context(), content.Request{Brief: "Remind shoppers"}, func(string) {})
			if got != nil || !reflect.DeepEqual(err, tt.wantErr) {
				t.Errorf("WriteDraft = %q, %#v, want %#v", got, err, tt.wantErr)
			}
		})
	}
}

func TestClaudeDraftFailures(t *testing.T) {
	t.Parallel()

	overloaded := "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"secret\"}}\n\n"
	start := events("", `{"sms":"secret`)
	busy := failure(http.StatusTooManyRequests, "rate_limit_error", nil)
	tests := []struct {
		name         string
		replies      []func() (*http.Response, error)
		wantRequests int
		wantOK       bool
		wantLog      []string
	}{
		{"wrong key", []func() (*http.Response, error){failure(401, "authentication_error", nil)}, 1, false, []string{"the API key isn't accepted", "status=401"}},
		{"busy", []func() (*http.Response, error){busy, busy, busy}, 3, false, []string{"too many requests"}},
		{"busy once", []func() (*http.Response, error){busy, stream(events("end_turn", draftAnswer), nil)}, 2, true, []string{"too many requests"}},
		{"never connected", slices.Repeat([]func() (*http.Response, error){lostConnection}, 3), 3, false, []string{"no connection"}},
		// The marketer has seen a part of the answer, so these aren't repeated.
		{"overloaded halfway", []func() (*http.Response, error){stream(start+overloaded, nil)}, 1, false, []string{"broke off", "request_id=req_123"}},
		{"connection lost halfway", []func() (*http.Response, error){stream(start, errors.New("secret address"))}, 1, false, []string{"broke off", "request_id=req_123"}},
		{"connection closed halfway", []func() (*http.Response, error){stream(start, nil)}, 1, false, []string{"broke off", "request_id=req_123"}},
		{"another page answers", []func() (*http.Response, error){stream("<html>secret</html>", nil)}, 1, false, []string{"broke off", "request_id=req_123"}},
		{"nonsense", []func() (*http.Response, error){stream("event: message_start\ndata: secret\n\n", nil)}, 1, false, []string{"broke off", "request_id=req_123"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				api := &fakeAnthropic{replies: tt.replies}
				model, log := api.claude(llm.DefaultModel)
				got, err := model.WriteDraft(t.Context(), content.Request{Brief: "Remind secret shoppers"}, func(string) {})
				if (err == nil) != tt.wantOK || (got != nil) != tt.wantOK {
					t.Errorf("WriteDraft = %q, %v, want success: %t", got, err, tt.wantOK)
				}
				if _, unusable := errors.AsType[*segment.Rejection](err); unusable {
					t.Error("a failure counts as an unusable answer, so Claude would be asked again")
				}
				if len(api.requests) != tt.wantRequests {
					t.Errorf("%d requests, want %d", len(api.requests), tt.wantRequests)
				}
				checkClaudeLog(t, log, tt.wantLog)
			})
		})
	}
}

// A marketer who leaves must not cost any more money. This test uses a real connection to a local server,
// because only that shows whether the request ends.
func TestClaudeStopsWriting(t *testing.T) {
	t.Parallel()

	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, events("", `{"sms":"Hi`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(stopped)
	}))
	t.Cleanup(server.Close)

	var log bytes.Buffer
	model := llm.NewClaude(plantedKey, llm.DefaultModel, slog.New(slog.NewTextHandler(&log, nil)), option.WithBaseURL(server.URL))
	ctx, leave := context.WithTimeout(t.Context(), 10*time.Second) // in case no piece arrives
	defer leave()
	_, err := model.WriteDraft(ctx, content.Request{Brief: "Remind shoppers"}, func(string) { leave() })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want canceled", err)
	}
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("the request to Claude is still open")
	}
	if log.Len() > 0 {
		t.Errorf("log = %q, want nothing, because nothing is broken", log.String())
	}
}
