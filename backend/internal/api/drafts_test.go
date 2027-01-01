package api_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/api"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

// draftModel gives one reply per attempt. Nothing asks it for an audience.
type draftModel struct {
	segment.Model
	replies []draftReply
	asked   int
}

type draftReply struct {
	pieces []string
	err    error
}

func (m *draftModel) WriteDraft(_ context.Context, _ content.Request, onPiece func(string)) ([]byte, error) {
	m.asked++
	if m.asked > len(m.replies) {
		return nil, errors.New("asked too often")
	}
	r := m.replies[m.asked-1]
	for _, piece := range r.pieces {
		onPiece(piece)
	}
	return []byte(strings.Join(r.pieces, "")), r.err
}

const (
	draftRequest  = `{"brief":"Remind secret shoppers","reader":{"provider":"mock"},"audience":{"answer":"everyone"}}`
	goodDraft     = `{"sms":"Hi {{first_name}}","subject":"News","body":"secret <b>\n"}`
	savedCampaign = `"campaign":{"id":1,"version":1,"bySms":1,"byEmail":1}`
	goodCheck     = `{"ready":true,"problems":[],"preview":{"sms":"Hi Ada","subject":"News","body":"secret <b>\n"}}`
)

func newDraftHandler(db api.Database, model content.Model) (http.Handler, *bytes.Buffer) {
	var log bytes.Buffer
	return api.NewHandler(db, model.(api.Model), "", slog.New(slog.NewTextHandler(&log, nil))), &log
}

func postDrafts(handler http.Handler, body string) *httptest.ResponseRecorder {
	return send(handler, http.MethodPost, "/api/drafts", body)
}

func send(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body)))
	return rec
}

func event(name, data string) string { return "event: " + name + "\ndata: " + data + "\n\n" }

func TestDraftsArriveAsEvents(t *testing.T) {
	t.Parallel()

	good := draftReply{pieces: []string{`{"sms":"Hi {{first_`, `name}}","subject":"News`, `","body":"secret <b>\n"}`}}
	goodEvents := event("text", `{"part":"sms","text":"Hi {{first_"}`) +
		event("text", `{"part":"sms","text":"name}}"}`) + event("text", `{"part":"subject","text":"News"}`) +
		event("text", `{"part":"body","text":"secret <b>\n"}`) +
		event("finished", `{"draft":`+goodDraft+`,"check":`+goodCheck+`,`+savedCampaign+`}`)
	long := `{"sms":"` + strings.Repeat("ş", 161) + `","subject":"{{x}}","body":"a"}`

	tests := []struct {
		name    string
		replies []draftReply
		want    string
		wantLog string // empty if nothing is logged
	}{
		{"ready", []draftReply{good}, goodEvents, ""},
		{"corrected", []draftReply{{pieces: []string{`{"sms":"a"}`}}, good},
			event("text", `{"part":"sms","text":"a"}`) + event("correcting", `{}`) + goodEvents, ""},
		{"still not ready", []draftReply{{pieces: []string{long}}, {pieces: []string{long}}},
			strings.Repeat(event("text", `{"part":"sms","text":"`+strings.Repeat("ş", 161)+`"}`)+
				event("text", `{"part":"subject","text":"{{x}}"}`)+event("text", `{"part":"body","text":"a"}`)+"|", 2) +
				event("finished", `{"draft":`+long+`,"check":{"ready":false,"problems":[`+
					`{"part":"sms","kind":"too_long","limit":160,"longest":161,"people":1},`+
					`{"part":"subject","kind":"unknown_variable","found":"{{x}}"}],"split":{"people":1,"parts":3},"preview":`+long+`},`+savedCampaign+`}`), ""},
		{"broken off", []draftReply{{[]string{`{"sms":"secret`}, errors.New("secret error")}},
			event("text", `{"part":"sms","text":"secret"}`) + event("failed", `{"error":"model_failed"}`), "the model failed"},
		{"refused halfway", []draftReply{{[]string{`{"sms":"secret`}, segment.ErrRefused}},
			event("text", `{"part":"sms","text":"secret"}`) + event("failed", `{"error":"brief_refused"}`), "the model refused"},
		{"never usable", []draftReply{{pieces: []string{"secret"}}, {pieces: []string{"secret"}}},
			event("correcting", `{}`) + event("failed", `{"error":"invalid_answer"}`), "invalid answer twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			handler, log := newDraftHandler(testdb.Fake{}, &draftModel{replies: tt.replies})
			rec := postDrafts(handler, draftRequest)
			want := strings.Replace(strings.Replace(tt.want, "|", event("correcting", `{}`), 1), "|", "", 1)
			if rec.Code != http.StatusOK || rec.Body.String() != want {
				t.Errorf("status %d with\n%s\nwant 200 with\n%s", rec.Code, rec.Body, want)
			}
			for name, want := range map[string]string{"Content-Type": "text/event-stream", "Cache-Control": "no-store", "X-Accel-Buffering": "no"} {
				if got := rec.Header().Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			if tt.wantLog == "" && log.Len() > 0 || !strings.Contains(log.String(), tt.wantLog) || strings.Contains(log.String(), "secret") {
				t.Errorf("log = %q, want only %q", log, tt.wantLog)
			}
		})
	}
}

// As long as nothing has arrived, the status code says that there is no draft.
func TestDraftsRefused(t *testing.T) {
	t.Parallel()

	const reader = `"reader":{"provider":"mock"}`
	good := []draftReply{{pieces: []string{goodDraft}}}
	tests := []struct {
		name       string
		db         testdb.Fake
		body       string
		replies    []draftReply
		wantStatus int
		want       string
		wantAsked  int
	}{
		{"failed", testdb.Fake{}, draftRequest, []draftReply{{err: errors.New("secret")}}, 502, "model_failed", 1},
		{"refused", testdb.Fake{}, draftRequest, []draftReply{{err: segment.ErrRefused}}, 422, "brief_refused", 1},
		{"database down", testdb.Fake{Err: errors.New("secret address")}, draftRequest, good, 503, "database_unavailable", 0},
		{"nobody can be reached", testdb.Fake{Empty: true}, draftRequest, good, 409, "nobody_reachable", 0},
		{"wrong reader", testdb.Fake{}, strings.Replace(draftRequest, `"provider":"mock"`, `"provider":"claude","model":"a"`, 1), good, 409, "model_changed", 0},
		{"no reader", testdb.Fake{}, `{"brief":"Hello","audience":{"answer":"everyone"}}`, good, 409, "model_changed", 0},
		{"no brief", testdb.Fake{}, `{` + reader + `,"audience":{"answer":"everyone"}}`, good, 400, "brief_empty", 0},
		{"long brief", testdb.Fake{}, `{"brief":"` + strings.Repeat("a", 2001) + `",` + reader + `,"audience":{"answer":"everyone"}}`, good, 400, "brief_too_long", 0},
		{"no audience", testdb.Fake{}, `{"brief":"Hello",` + reader + `}`, good, 400, "invalid_request", 0},
		{"audience without people", testdb.Fake{}, `{"brief":"Hello",` + reader + `,"audience":{"answer":"no_audience"}}`, good, 400, "invalid_request", 0},
		{"changed audience", testdb.Fake{}, `{"brief":"Hello",` + reader + `,"audience":{"answer":"rule","rule":{"conditions":[]}}}`, good, 400, "invalid_request", 0},
		{"audience of another brief", testdb.Fake{}, `{"brief":"People in Istanbul",` + reader + `,"audience":{"answer":"everyone"}}`, good, 400, "invalid_request", 0},
		{"unknown value", testdb.Fake{}, `{"brief":"Hello",` + reader + `,"audience":{"answer":"everyone"},"approved":true}`, good, 400, "invalid_request", 0},
		{"not JSON", testdb.Fake{}, `Hello`, good, 400, "invalid_request", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			model := &draftModel{replies: tt.replies}
			handler, log := newDraftHandler(tt.db, model)
			checkResponse(t, postDrafts(handler, tt.body), tt.wantStatus, `{"error":"`+tt.want+`"}`)
			if model.asked != tt.wantAsked {
				t.Errorf("the model was asked %d times, want %d", model.asked, tt.wantAsked)
			}
			if strings.Contains(log.String(), "secret") {
				t.Errorf("log = %q, which contains details", log)
			}
		})
	}
}

// waitingModel writes the start of a draft and then waits until it is told to go on, or is stopped.
type waitingModel struct {
	segment.Model
	goOn    chan struct{}
	stopped chan struct{}
}

func (m waitingModel) WriteDraft(ctx context.Context, _ content.Request, onPiece func(string)) ([]byte, error) {
	onPiece(`{"sms":"Hi`)
	select {
	case <-m.goOn:
		onPiece(`","subject":"b","body":"c"}`)
		return []byte(`{"sms":"Hi","subject":"b","body":"c"}`), nil
	case <-ctx.Done():
		close(m.stopped)
		return nil, ctx.Err()
	}
}

// These two use a real connection, because only that shows what the browser gets, and when.
func TestDraftsArriveBeforeTheAnswerIsComplete(t *testing.T) {
	t.Parallel()

	model := waitingModel{goOn: make(chan struct{}), stopped: make(chan struct{})}
	body, _ := openDrafts(t, t.Context(), model)
	if line := readLine(t, body); line != "event: text" {
		t.Fatalf("first line = %q, want a text", line)
	}
	close(model.goOn)
	rest, err := io.ReadAll(body)
	if err != nil || !strings.Contains(string(rest), "event: finished") {
		t.Errorf("rest = %q, %v, want the finished draft", rest, err)
	}
}

func TestDraftsStopWhenTheMarketerLeaves(t *testing.T) {
	t.Parallel()

	model := waitingModel{goOn: make(chan struct{}), stopped: make(chan struct{})}
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	body, log := openDrafts(t, ctx, model)
	readLine(t, body)
	leave()
	select {
	case <-model.stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("the model is still writing")
	}
	if log() != "" {
		t.Errorf("log = %q, want nothing, because nothing is broken", log())
	}
}

// openDrafts asks a real server for a draft. The log is complete once the returned function runs, because it
// stops the server first.
func openDrafts(t *testing.T, ctx context.Context, model content.Model) (*bufio.Reader, func() string) {
	t.Helper()
	handler, log := newDraftHandler(testdb.Fake{}, model)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/drafts", strings.NewReader(draftRequest))
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("ask for a draft: %v", err)
	}
	t.Cleanup(func() { response.Body.Close() })
	return bufio.NewReader(response.Body), func() string {
		server.Close()
		return log.String()
	}
}

func readLine(t *testing.T, body *bufio.Reader) string {
	t.Helper()
	lines := make(chan string, 1)
	go func() {
		line, _ := body.ReadString('\n')
		lines <- strings.TrimSpace(line)
	}()
	select {
	case line := <-lines:
		return line
	case <-time.After(10 * time.Second):
		t.Fatal("nothing arrived")
		return ""
	}
}

// The page sends this value back to get the texts.
func TestAudienceCanBeSentBack(t *testing.T) {
	t.Parallel()

	const answer = `{"answer":"rule","rule":{"conditions":[{"field":"city","operator":"in","cities":["Istanbul"]},{"field":"last_cart_add","operator":"within_days","days":30}]}}`
	model := struct {
		*fakeModel
		content.Model
	}{&fakeModel{answer: answer}, &draftModel{replies: []draftReply{{pieces: []string{goodDraft}}}}}
	handler, _ := newDraftHandler(testdb.Fake{}, model)
	const brief = `{"brief":"People in Istanbul","reader":{"provider":"mock"}`
	rec := postAudience(handler, brief+`}`)
	_, rest, found := strings.Cut(rec.Body.String(), `"selection":`)
	if !found || !strings.HasPrefix(rest, answer) {
		t.Fatalf("response = %s, want the selection %s", rec.Body, answer)
	}
	if rec := postDrafts(handler, brief+`,"audience":`+answer+`}`); !strings.Contains(rec.Body.String(), "event: finished") {
		t.Errorf("drafts = %s, want a finished one", rec.Body)
	}

	model.fakeModel.answer = `{"answer":"no_audience"}`
	if rec := postAudience(handler, `{"brief":"Hello","reader":{"provider":"mock"}}`); strings.Contains(rec.Body.String(), "selection") {
		t.Errorf("response = %s, want no selection without an audience", rec.Body)
	}
}

// Saving needs a campaign in the database, so the rest is in TestApproval.
func TestSaveDraftRefused(t *testing.T) {
	t.Parallel()

	request := func(draft string) string { return `{"version":2,"draft":` + draft + `}` }
	tests := []struct {
		name       string
		id         string
		body       string
		wantStatus int
		want       string
		wantLog    string // empty if nothing is logged
	}{
		{"endless", "1", request(`{"sms":"` + strings.Repeat("a", 200_000) + `","subject":"b","body":"c"}`), 400, "draft_too_long", ""},
		{"database down", "1", request(goodDraft), 503, "database_unavailable", "no check"},
		{"unknown value", "1", request(`{"sms":"a","subject":"b","body":"c","approved":true}`), 400, "invalid_request", ""},
		{"text that PostgreSQL can't save", "1", request(`{"sms":"a\u0000","subject":"b","body":"c"}`), 400, "invalid_request", ""},
		{"huge version", "1", `{"version":3000000000,"draft":` + goodDraft + `}`, 400, "invalid_request", ""},
		{"not JSON", "1", `Hello`, 400, "invalid_request", ""},
		{"no number", "one", request(goodDraft), 404, "unknown_campaign", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			model := &draftModel{}
			handler, log := newDraftHandler(testdb.Fake{Err: errors.New("secret address")}, model)
			checkResponse(t, send(handler, http.MethodPut, "/api/campaigns/"+tt.id+"/draft", tt.body), tt.wantStatus, `{"error":"`+tt.want+`"}`)
			if model.asked > 0 {
				t.Error("the model was asked")
			}
			if tt.wantLog == "" && log.Len() > 0 || !strings.Contains(log.String(), tt.wantLog) || strings.Contains(log.String(), "secret") {
				t.Errorf("log = %q, want only %q", log, tt.wantLog)
			}
		})
	}
}

// A marketer who goes on writing cancels the older check.
func TestCheckEditedDraftCanceledByClient(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		handler, log := newDraftHandler(testdb.Fake{Hangs: true}, &draftModel{})
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		start := time.Now()
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodPut, "http://localhost/api/campaigns/1/draft",
			strings.NewReader(`{"version":2,"draft":`+goodDraft+`}`)))
		if took := time.Since(start); took != time.Second {
			t.Errorf("the database was asked for %v, want it to stop with the request after 1 second", took)
		}
		if log.Len() > 0 {
			t.Errorf("log = %q, want nothing", log)
		}
	})
}
