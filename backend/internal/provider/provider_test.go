package provider_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/provider"
)

// The clock is fake, and the requests have no key, so that they need no database. They count for the limit too.
func TestLimitsEachChannel(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		server := provider.New(nil, provider.Behavior{}, slog.New(slog.DiscardHandler))
		send := func(channel string, times int) (refused int) {
			t.Helper()
			for range times {
				w := httptest.NewRecorder()
				server.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/"+channel, strings.NewReader("{}")))
				switch {
				case w.Code == http.StatusTooManyRequests && w.Header().Get("Retry-After") != "":
					refused++
				case w.Code != http.StatusBadRequest:
					t.Fatalf("status = %d, Retry-After = %q", w.Code, w.Header().Get("Retry-After"))
				}
			}
			return refused
		}

		if n := send("sms", 60); n != 0 {
			t.Errorf("%d of 60 refused, want 0", n)
		}
		time.Sleep(600 * time.Millisecond)
		if n := send("sms", 50); n != 10 {
			t.Errorf("%d of 50 more refused in the same second, want 10", n)
		}
		if n := send("email", 100); n != 0 {
			t.Errorf("%d emails refused, want 0, because they have their own limit", n)
		}
		// Any second counts, not only whole ones. By now, the first 60 are more than a second ago.
		time.Sleep(400 * time.Millisecond)
		if n := send("sms", 60); n != 10 {
			t.Errorf("%d of 60 refused, want 10, because 50 came 0.4s ago", n)
		}
		time.Sleep(time.Second)
		if n := send("sms", 100); n != 0 {
			t.Errorf("%d of 100 refused a second later, want 0", n)
		}
	})
}
