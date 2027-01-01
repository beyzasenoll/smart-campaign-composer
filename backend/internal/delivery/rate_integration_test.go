//go:build integration

package delivery_test

import (
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/provider"
)

// Two workers share the limit, and repeats count too. The provider itself measures how many requests arrive.
//
// This test doesn't run together with others, because a busy computer can hold requests back and then let many through
// at once.
func TestLimitIsShared(t *testing.T) {
	db := newQueue(t, 300, "sms", "email")
	behavior, err := provider.Shares{Error: 10, Lost: 6, Silent: 2, Throttled: 0.3}.Behavior()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(provider.New(db, behavior, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(server.Close)
	timing := quick
	timing.RequestTimeout = 2 * time.Second // otherwise the silent requests take most of the time
	for _, name := range []string{"a", "b"} {
		startWorker(t, connect(t, db.Config().ConnString()), name, server.URL, timing)
	}
	waitUntilDone(t, db)

	response, err := http.Get(server.URL + "/stats")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var stats map[string]struct{ Requests, MostInOneSecond, Accepted, Repeats int }
	if err := json.UnmarshalRead(response.Body, &stats, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	for _, channel := range []string{"sms", "email"} {
		got := stats[channel]
		t.Logf("%s: %+v", channel, got)
		if got.MostInOneSecond > 100 {
			t.Errorf("%s: %d requests in one second, want at most 100", channel, got.MostInOneSecond)
		}
		if got.Requests <= 300 || got.Repeats == 0 {
			t.Errorf("%s: %d requests, and %d repeats of accepted messages, want that some are repeated", channel, got.Requests, got.Repeats)
		}
		if n := number(t, db, "SELECT count(DISTINCT worker) FROM attempts JOIN messages ON id = message_id WHERE channel = $1", channel); n != 2 {
			t.Errorf("%s: %d workers sent something, want 2", channel, n)
		}
		// A request can time out before it reaches the provider, but never the other way round.
		if n := number(t, db, "SELECT count(*) FROM attempts JOIN messages ON id = message_id WHERE channel = $1", channel); n < got.Requests {
			t.Errorf("%s: the workers know %d requests, but the provider got %d", channel, n, got.Requests)
		}
		if n := number(t, db, "SELECT count(*) FROM messages WHERE channel = $1 AND status = 'sent'", channel); n != got.Accepted || n < 290 {
			t.Errorf("%s: %d messages are sent and %d accepted, want almost 300 of both", channel, n, got.Accepted)
		}
	}
	if n := number(t, db, `
		SELECT count(*) FROM messages m FULL JOIN provider_messages p ON p.key = m.key::text
		WHERE (m.status IS NOT DISTINCT FROM 'sent') <> (p.key IS NOT NULL)`); n != 0 {
		t.Errorf("%d messages are sent but not accepted, or the other way round", n)
	}
}
