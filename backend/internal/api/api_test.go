package api_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/api"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Nothing listens on port 1, so this database is always down.
const downURL = "postgres://planted-user:planted-password@127.0.0.1:1/planted-db"

func TestHealthzWhileDatabaseIsDown(t *testing.T) {
	t.Parallel()

	handler, _ := newHandler(t, downURL)
	checkResponse(t, get(handler, "/healthz"), http.StatusOK, `{"status":"ok"}`)
}

func TestReadyzWhileDatabaseIsDown(t *testing.T) {
	t.Parallel()

	handler, log := newHandler(t, downURL)
	checkResponse(t, get(handler, "/readyz"), http.StatusServiceUnavailable, `{"status":"unavailable"}`)
	checkLog(t, log, "connection refused")
}

// A browser that leaves the page cancels its request. That says nothing about the database.
func TestReadyzCanceledByClient(t *testing.T) {
	t.Parallel()

	handler, log := newHandler(t, downURL)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil))

	if log.Len() > 0 {
		t.Errorf("log = %q, want nothing", log)
	}
}

// Otherwise any website that the marketer visits could send briefs to Claude, and the marketer would pay.
func TestOtherWebsitesCanSendNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		headers map[string]string
		refused bool
	}{
		{"another website", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://other.example"}, true},
		{"another port on this computer", map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "http://localhost:9999"}, true},
		{"another website in an older browser", map[string]string{"Origin": "https://other.example"}, true},
		{"a form in a hidden frame", map[string]string{"Origin": "null"}, true},
		{"the page", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://localhost:3000"}, false},
		{"the page in an older browser", map[string]string{"Origin": "http://localhost:3000"}, false},
		{"no browser", nil, false},
	}
	for _, path := range []string{"/api/audience", "/api/drafts", "/api/drafts/check"} {
		for _, tt := range tests {
			t.Run(path+" from "+tt.name, func(t *testing.T) {
				t.Parallel()
				handler, log := newHandler(t, downURL)
				request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
				request.Host = "localhost:3000"
				for name, value := range tt.headers {
					request.Header.Set(name, value)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, request)
				if tt.refused {
					checkResponse(t, rec, http.StatusForbidden, `{"error":"wrong_origin"}`)
				} else if rec.Code == http.StatusForbidden {
					t.Errorf("status %d with %s, want that it isn't refused", rec.Code, rec.Body)
				}
				if log.Len() > 0 {
					t.Errorf("log = %q, want nothing", log)
				}
			})
		}
	}
}

// The page tells the marketer who will read the brief.
func TestModelInfo(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"":                  `{"provider":"mock"}`,
		"claude-sonnet-5-6": `{"provider":"claude","model":"claude-sonnet-5-6"}`,
	} {
		handler := api.NewHandler(newPool(t, downURL), nil, name, slog.New(slog.DiscardHandler))
		checkResponse(t, get(handler, "/api/model"), http.StatusOK, want)
	}
}

func TestUnsupportedRequests(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{name: "writing to healthz", method: http.MethodPost, path: "/healthz", want: http.StatusMethodNotAllowed},
		{name: "writing to readyz", method: http.MethodPost, path: "/readyz", want: http.StatusMethodNotAllowed},
		{name: "reading an audience", method: http.MethodGet, path: "/api/audience", want: http.StatusMethodNotAllowed},
		{name: "reading drafts", method: http.MethodGet, path: "/api/drafts", want: http.StatusMethodNotAllowed},
		{name: "unknown address", method: http.MethodGet, path: "/unknown", want: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, _ := newHandler(t, downURL)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))

			if rec.Code != tt.want {
				t.Errorf("%s %s: status = %d, want %d", tt.method, tt.path, rec.Code, tt.want)
			}
		})
	}
}

// newHandler returns the API's handler for a database, and its log.
func newHandler(t *testing.T, databaseURL string) (http.Handler, *bytes.Buffer) {
	t.Helper()
	return newHandlerForPool(newPool(t, databaseURL))
}

func newHandlerForPool(db *pgxpool.Pool) (http.Handler, *bytes.Buffer) {
	return newHandlerForPoolAndModel(db, nil)
}

func newHandlerWithModel(t *testing.T, databaseURL string, model segment.Model) (http.Handler, *bytes.Buffer) {
	t.Helper()
	return newHandlerForPoolAndModel(newPool(t, databaseURL), model)
}

func newHandlerForPoolAndModel(db *pgxpool.Pool, model segment.Model) (http.Handler, *bytes.Buffer) {
	var log bytes.Buffer
	return api.NewHandler(db, audienceOnly{model}, "", slog.New(slog.NewTextHandler(&log, nil))), &log
}

// audienceOnly is for tests that don't ask for texts.
type audienceOnly struct{ segment.Model }

func (audienceOnly) WriteDraft(context.Context, content.Request, func(string)) ([]byte, error) {
	return nil, errors.New("the test doesn't expect this")
}

func newPool(t *testing.T, databaseURL string) *pgxpool.Pool {
	t.Helper()
	config, err := database.ParseURL(databaseURL) // as in the real program
	if err != nil {
		t.Fatalf("parse database URL: %v", err)
	}
	db, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatalf("create connection pool: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

func get(handler http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func checkResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantBody string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Errorf("status = %d, want %d", rec.Code, wantStatus)
	}
	if got, want := rec.Header().Get("Content-Type"), "application/json"; got != want {
		t.Errorf("Content-Type = %q, want %q", got, want)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != wantBody {
		t.Errorf("body = %q, want %q", got, wantBody)
	}
}

// checkLog checks that the log gives the reason but no connection details.
func checkLog(t *testing.T, log *bytes.Buffer, reason string) {
	t.Helper()
	if !strings.Contains(log.String(), reason) {
		t.Errorf("log = %q, want it to contain %q", log, reason)
	}
	for _, secret := range []string{"planted", "127.0.0.1"} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("log contains connection details (%s): %q", secret, log)
		}
	}
}
