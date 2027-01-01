package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
		{"empty brief", `{"brief":""}`, http.StatusBadRequest, "brief_empty"},
		{"blank brief", `{"brief":" \n\t"}`, http.StatusBadRequest, "brief_empty"},
		{"only invisible characters", `{"brief":"\u200b\ufeff \u2060"}`, http.StatusBadRequest, "brief_empty"},
		{"no brief", `{}`, http.StatusBadRequest, "brief_empty"},
		{"2,001 characters", `{"brief":"` + strings.Repeat("a", 2001) + `"}`, http.StatusBadRequest, "brief_too_long"},
		{"2,001 characters with two bytes", `{"brief":"` + strings.Repeat("ş", 2001) + `"}`, http.StatusBadRequest, "brief_too_long"},
		{"huge brief", `{"brief":"` + strings.Repeat("a", 1_000_000) + `"}`, http.StatusBadRequest, "brief_too_long"},
		{"not JSON", `brief=Hello`, http.StatusBadRequest, "invalid_request"},
		{"no body", ``, http.StatusBadRequest, "invalid_request"},
		{"brief isn't text", `{"brief":["Hello"]}`, http.StatusBadRequest, "invalid_request"},
		{"unknown value", `{"brief":"Hello","approved":true}`, http.StatusBadRequest, "invalid_request"},
		{"text after the JSON", `{"brief":"Hello"} Hello`, http.StatusBadRequest, "invalid_request"},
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
			checkResponse(t, postAudience(handler, `{"brief":"`+brief+`"}`), http.StatusServiceUnavailable, `{"error":"database_unavailable"}`)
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
		httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/audience", strings.NewReader(`{"brief":"Hello"}`)))
	if log.Len() > 0 {
		t.Errorf("log = %q, want nothing", log)
	}
}

func postAudience(handler http.Handler, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/audience", strings.NewReader(body)))
	return rec
}
