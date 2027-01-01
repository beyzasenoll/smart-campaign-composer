package api_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/api"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// fakeModel gives the same answer to every brief.
type fakeModel struct {
	answer string
	err    error
	asked  int
}

func (m *fakeModel) ProposeAudience(context.Context, segment.Request) ([]byte, error) {
	m.asked++
	return []byte(m.answer), m.err
}

func TestAudienceRefusesRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		body       string
		wantStatus int
		want       string
	}{
		{"empty brief", `{"reader":{"provider":"mock"},"brief":""}`, http.StatusBadRequest, "brief_empty"},
		{"blank brief", `{"reader":{"provider":"mock"},"brief":" \n\t"}`, http.StatusBadRequest, "brief_empty"},
		{"only invisible characters", `{"reader":{"provider":"mock"},"brief":"\u200b\ufeff \u2060"}`, http.StatusBadRequest, "brief_empty"},
		{"no brief", `{"reader":{"provider":"mock"}}`, http.StatusBadRequest, "brief_empty"},
		{"2,001 characters", `{"reader":{"provider":"mock"},"brief":"` + strings.Repeat("a", 2001) + `"}`, http.StatusBadRequest, "brief_too_long"},
		{"2,001 characters with two bytes", `{"reader":{"provider":"mock"},"brief":"` + strings.Repeat("ş", 2001) + `"}`, http.StatusBadRequest, "brief_too_long"},
		{"huge brief", `{"reader":{"provider":"mock"},"brief":"` + strings.Repeat("a", 1_000_000) + `"}`, http.StatusBadRequest, "brief_too_long"},
		{"not JSON", `brief=Hello`, http.StatusBadRequest, "invalid_request"},
		{"no body", ``, http.StatusBadRequest, "invalid_request"},
		{"brief isn't text", `{"reader":{"provider":"mock"},"brief":["Hello"]}`, http.StatusBadRequest, "invalid_request"},
		{"unknown value", `{"reader":{"provider":"mock"},"brief":"Hello","approved":true}`, http.StatusBadRequest, "invalid_request"},
		{"text after the JSON", `{"reader":{"provider":"mock"},"brief":"Hello"} Hello`, http.StatusBadRequest, "invalid_request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model := &fakeModel{answer: `{"answer":"everyone"}`}
			handler, log := newHandlerWithModel(t, downURL, model)
			checkResponse(t, postAudience(handler, tt.body), tt.wantStatus, `{"error":"`+tt.want+`"}`)
			if model.asked > 0 {
				t.Error("the model was asked")
			}
			if log.Len() > 0 {
				t.Errorf("log = %q, want nothing, because the brief is at fault", log)
			}
		})
	}
}

// The API can restart with other settings while the page is open. Then the page shows the wrong model, and the
// brief must not go anywhere before the marketer knows.
func TestAudienceRefusesWrongReader(t *testing.T) {
	t.Parallel()

	const mock, sonnet, opus = `{"provider":"mock"}`, `{"provider":"claude","model":"claude-sonnet-5-6"}`, `{"provider":"claude","model":"claude-opus-5-6"}`
	tests := []struct {
		name      string
		modelName string // what the API uses
		reader    string // what the page showed
		refused   bool
	}{
		{"mock", "", mock, false},
		{"Claude", "claude-sonnet-5-6", sonnet, false},
		{"mock shown, but Claude reads", "claude-sonnet-5-6", mock, true},
		{"Claude shown, but the mock reads", "", sonnet, true},
		{"another Claude model", "claude-sonnet-5-6", opus, true},
		{"nothing shown", "claude-sonnet-5-6", `null`, true},
		{"a Claude model called mock", "mock", mock, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			model := &fakeModel{}
			handler := api.NewHandler(newPool(t, downURL), audienceOnly{model}, tt.modelName, slog.New(slog.DiscardHandler))
			rec := postAudience(handler, `{"brief":"Hello","reader":`+tt.reader+`}`)
			if tt.refused {
				checkResponse(t, rec, http.StatusConflict, `{"error":"model_changed"}`)
			} else {
				checkResponse(t, rec, http.StatusServiceUnavailable, `{"error":"database_unavailable"}`) // got past the check
			}
			if model.asked > 0 {
				t.Error("the model was asked")
			}
		})
	}
}

func TestAudienceWhileDatabaseIsDown(t *testing.T) {
	t.Parallel()

	// The longest brief that is allowed. If it were refused, the database wouldn't matter. Written this
	// way, each character takes the most space that JSON allows.
	for name, brief := range map[string]string{
		"short": "secret shoppers", "2,000 characters": strings.Repeat("ş", 2000), "2,000 long characters": strings.Repeat(`\ud83d\ude42`, 2000),
		"2,000 characters and an invisible one": strings.Repeat("a", 2000) + `\u200b`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := &fakeModel{err: errors.New("must not be asked")}
			handler, log := newHandlerWithModel(t, downURL, model)
			checkResponse(t, postAudience(handler, `{"reader":{"provider":"mock"},"brief":"`+brief+`"}`), http.StatusServiceUnavailable, `{"error":"database_unavailable"}`)
			checkLog(t, log, "connection refused")
			if strings.Contains(log.String(), "secret") {
				t.Errorf("log = %q, which contains the brief", log)
			}
		})
	}
}

// A marketer who leaves the page cancels the request. Nothing is broken then.
func TestAudienceCanceledByClient(t *testing.T) {
	t.Parallel()

	handler, log := newHandlerWithModel(t, downURL, &fakeModel{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	handler.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/api/audience", strings.NewReader(`{"reader":{"provider":"mock"},"brief":"Hello"}`)))
	if log.Len() > 0 {
		t.Errorf("log = %q, want nothing", log)
	}
}

func postAudience(handler http.Handler, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://localhost/api/audience", strings.NewReader(body)))
	return rec
}
