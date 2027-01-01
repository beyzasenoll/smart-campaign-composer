//go:build integration

package api_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

// addStartedCampaign adds a campaign with an SMS that was sent with the second request, and an email that waits.
func addStartedCampaign(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	if _, err := conn.Exec(t.Context(), `
		INSERT INTO campaigns (brief, audience, audience_at, sms, subject, body, recipients, approved_at, started_at)
		VALUES ('Two words', '{}', now(), 'secret', 'secret', 'secret', '', now(), now());
		INSERT INTO messages (campaign_id, user_id, channel, address, subject, body, next_attempt_at, status) VALUES
			(1, 1, 'sms', '+900000000001', NULL, 'secret', now(), 'sent'), (1, 3, 'email', 'test@example.com', 'secret', 'secret', now(), 'waiting');
		INSERT INTO attempts (message_id, number, worker, started_at, finished_at, result, status_code) VALUES
			(1, 1, 'w', now() - interval '60 s', now() - interval '59.5 s', 'error', 500),
			(1, 2, 'w', now() - interval '50 s', now() - interval '49.75 s', 'accepted', 200)`); err != nil {
		t.Fatal(err)
	}
}

// openEvents listens to the campaigns on a real server. The first function returns the data of the next event, or
// nothing if the stream has ended.
func openEvents(t *testing.T, handler http.Handler) (next func() string, leave func()) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/campaigns/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	if got := response.Header.Get("Content-Type"); response.StatusCode != http.StatusOK || got != "text/event-stream" {
		t.Fatalf("status = %d, Content-Type = %q, want a stream", response.StatusCode, got)
	}
	body := bufio.NewReader(response.Body)
	return func() string {
		t.Helper()
		switch line := readLine(t, body); line {
		case "":
			return ""
		case "event: campaigns":
		default:
			t.Fatalf("line = %q, want the next event", line)
		}
		data := readLine(t, body)
		readLine(t, body)
		return strings.TrimPrefix(data, "data: ")
	}, cancel
}

func TestProgressArrivesByItself(t *testing.T) {
	t.Parallel()

	databaseURL := newShop(t)
	conn := testdb.Connect(t, databaseURL)
	handler, log := newHandler(t, databaseURL)
	next, leave := openEvents(t, handler)
	if got := next(); got != "[]" {
		t.Errorf("first event = %s, want an empty list", got)
	}
	addStartedCampaign(t, conn)
	begin := time.Now()
	got := next()
	for got == "[]" {
		got = next()
	}
	if wait := time.Since(begin); wait > 2*time.Second {
		t.Errorf("the change arrived after %v, want at most 2s", wait)
	}
	want := `[{"id":1,"version":1,"brief":"Two words","started":true,"channels":[` +
		`{"channel":"sms","waiting":0,"sent":1,"skipped":0,"failed":0,"unknown":0,"requestsPerSecond":0,"repeats":1,"throttled":0,"averageMs":375,"pausedSeconds":0},` +
		`{"channel":"email","waiting":1,"sent":0,"skipped":0,"failed":0,"unknown":0,"requestsPerSecond":0,"repeats":0,"throttled":0,"averageMs":0,"pausedSeconds":0}]}]`
	if got != want {
		t.Errorf("event = %s, want %s", got, want)
	}
	leave()
	time.Sleep(100 * time.Millisecond)
	if log.Len() > 0 {
		t.Errorf("log = %q, want nothing, because nothing is broken", log)
	}
}

// The page then says that the numbers are old, and connects again.
func TestProgressEndsWithoutDatabase(t *testing.T) {
	t.Parallel()

	proxy, url := testdb.NewProxy(t, newShop(t))
	handler, _ := newHandler(t, url)
	next, _ := openEvents(t, handler)
	next()
	proxy.Refuse()
	for deadline := time.Now().Add(10 * time.Second); next() != ""; {
		if time.Now().After(deadline) {
			t.Fatal("the stream goes on without the database")
		}
	}
	checkResponse(t, get(handler, "/api/campaigns/events"), http.StatusServiceUnavailable, `{"error":"database_unavailable"}`)
}

func TestMetrics(t *testing.T) {
	t.Parallel()

	databaseURL := newShop(t)
	handler, _ := newHandler(t, databaseURL)
	addStartedCampaign(t, testdb.Connect(t, databaseURL))
	rec := get(handler, "/metrics")
	if got := rec.Header().Get("Content-Type"); rec.Code != http.StatusOK || got != "text/plain; version=0.0.4; charset=utf-8" {
		t.Errorf("status = %d, Content-Type = %q", rec.Code, got)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"# TYPE campaign_messages gauge\n",
		`campaign_messages{channel="sms",status="sent"} 1` + "\n",
		`campaign_messages{channel="email",status="waiting"} 1` + "\n",
		`campaign_messages{channel="email",status="unknown"} 0` + "\n",
		"# TYPE campaign_requests_total counter\n",
		`campaign_requests_total{channel="sms",result="error"} 1` + "\n",
		`campaign_requests_total{channel="sms",result="accepted"} 1` + "\n",
		`campaign_requests_total{channel="email",result="throttled"} 0` + "\n",
		"# TYPE campaign_response_seconds summary\n",
		`campaign_response_seconds_sum{channel="sms"} 0.75` + "\n",
		`campaign_response_seconds_count{channel="sms"} 2` + "\n",
		`campaign_response_seconds_count{channel="email"} 0` + "\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("no line %q in\n%s", want, body)
		}
	}
	for _, private := range []string{"secret", "Two words", "+90", "example.com", "Test"} {
		if strings.Contains(body, private) {
			t.Errorf("the metrics contain %q", private)
		}
	}
}

func TestMetricsWithoutDatabase(t *testing.T) {
	t.Parallel()

	handler, log := newHandler(t, downURL)
	checkResponse(t, get(handler, "/metrics"), http.StatusServiceUnavailable, `{"error":"database_unavailable"}`)
	checkLog(t, log, "connection refused")
}
