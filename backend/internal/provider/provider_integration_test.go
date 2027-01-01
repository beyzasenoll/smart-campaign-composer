//go:build integration

package provider_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/provider"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

const (
	sms   = `{"to":"+900000000001","text":"Hi Ada"}`
	email = `{"to":"ada@example.com","subject":"News","text":"Hi Ada"}`
)

func newDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db, err := pgxpool.New(t.Context(), testdb.ConnectWithTables(t).Config().ConnString())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

// newServer starts a provider on which these things go wrong, one for each request, and then nothing.
func newServer(t *testing.T, db *pgxpool.Pool, faults ...provider.Fault) (string, *bytes.Buffer) {
	t.Helper()
	var mu sync.Mutex
	var log bytes.Buffer
	behavior := provider.Behavior{
		Fault: func() provider.Fault {
			mu.Lock()
			defer mu.Unlock()
			if len(faults) == 0 {
				return provider.None
			}
			next := faults[0]
			faults = faults[1:]
			return next
		},
		Delay: func() time.Duration { return 0 },
	}
	server := httptest.NewServer(provider.New(db, behavior, slog.New(slog.NewTextHandler(&log, nil))))
	t.Cleanup(server.Close)
	return server.URL, &log
}

type reply struct {
	status     int
	id         string
	retryAfter string
	err        error
}

func post(t *testing.T, url, key, body string) reply {
	t.Helper()
	return postWithTimeout(t, url, key, body, time.Minute)
}

func postWithTimeout(t *testing.T, url, key, body string, timeout time.Duration) reply {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.GetBody = nil // otherwise Go repeats a lost request by itself
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return reply{err: err}
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	var answer struct {
		ID string `json:"id"`
	}
	json.Unmarshal(data, &answer)
	return reply{response.StatusCode, answer.ID, response.Header.Get("Retry-After"), err}
}

type stats struct {
	Requests        int `json:"requests"`
	MostInOneSecond int `json:"mostInOneSecond"`
	Accepted        int `json:"accepted"`
	Repeats         int `json:"repeats"`
}

func getStats(t *testing.T, url string) map[string]stats {
	t.Helper()
	response, err := http.Get(url + "/stats")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var s map[string]stats
	if err := json.UnmarshalRead(response.Body, &s); err != nil {
		t.Fatalf("read stats: %v", err)
	}
	return s
}

func TestAcceptsEachKeyOnce(t *testing.T) {
	t.Parallel()

	db := newDatabase(t)
	url, _ := newServer(t, db)
	first := post(t, url+"/sms", "key-1", sms)
	if first.status != http.StatusOK || first.id == "" {
		t.Fatalf("first request: %+v, want 200 with an ID", first)
	}
	if again := post(t, url+"/sms", "key-1", sms); again != first {
		t.Errorf("repeat: %+v, want the same answer %+v", again, first)
	}
	restarted, _ := newServer(t, db)
	if again := post(t, restarted+"/sms", "key-1", sms); again != first {
		t.Errorf("repeat after a restart: %+v, want the same answer %+v", again, first)
	}
	if other := post(t, url+"/sms", "key-2", sms); other.status != http.StatusOK || other.id == first.id {
		t.Errorf("another key: %+v, want 200 with another ID", other)
	}

	// The same key for something else is a mistake of the sender, and must not count as sent.
	for name, r := range map[string]reply{
		"another text":    post(t, url+"/sms", "key-1", strings.Replace(sms, "Hi", "Bye", 1)),
		"another address": post(t, url+"/sms", "key-1", strings.Replace(sms, "001", "002", 1)),
		"another channel": post(t, url+"/email", "key-1", email),
	} {
		if r.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %+v, want 422", name, r)
		}
	}
	// Repeats and the accepted messages survive a restart. The rest is only for the running provider.
	if got, want := getStats(t, restarted)["sms"], (stats{Requests: 1, MostInOneSecond: 1, Accepted: 2, Repeats: 2}); got != want {
		t.Errorf("stats = %+v, want %+v", got, want)
	}

	var saved string
	if err := db.QueryRow(t.Context(), "SELECT string_agg(p::text, ' ') FROM provider_messages p").Scan(&saved); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"Ada", "+90000"} {
		if strings.Contains(saved, secret) {
			t.Errorf("the provider saved %q: %s", secret, saved)
		}
	}
}

func TestAcceptsSimultaneousRequestsOnce(t *testing.T) {
	t.Parallel()

	url, _ := newServer(t, newDatabase(t))
	replies := make([]reply, 20)
	var wg sync.WaitGroup
	for i := range replies {
		wg.Go(func() { replies[i] = post(t, url+"/email", "key", email) })
	}
	wg.Wait()
	for _, r := range replies {
		if r.status != http.StatusOK || r != replies[0] {
			t.Errorf("reply = %+v, want the same as %+v", r, replies[0])
		}
	}
	if got := getStats(t, url)["email"]; got.Accepted != 1 || got.Repeats != 19 {
		t.Errorf("stats = %+v, want 1 accepted and 19 repeats", got)
	}
}

func TestFaults(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		fault    provider.Fault
		status   []int // empty if there is no answer
		accepted int
	}{
		"error":                     {provider.Error, []int{500, 503}, 0},
		"rejected":                  {provider.Rejected, []int{422}, 0},
		"throttled":                 {provider.Throttled, []int{429}, 0},
		"lost":                      {provider.Lost, nil, 0},
		"lost after accepting":      {provider.LostAfter, nil, 1},
		"no answer":                 {provider.Silent, nil, 0},
		"no answer after accepting": {provider.SilentAfter, nil, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			url, _ := newServer(t, newDatabase(t), tt.fault)
			silent, timeout := tt.fault == provider.Silent || tt.fault == provider.SilentAfter, time.Minute
			if silent {
				timeout = 5 * time.Second
			}
			r := postWithTimeout(t, url+"/sms", "key", sms, timeout)
			if len(tt.status) == 0 {
				if r.err == nil || errors.Is(r.err, context.DeadlineExceeded) != silent {
					t.Errorf("reply = %+v, want no answer", r)
				}
			} else if r.err != nil || r.status != tt.status[0] && r.status != tt.status[len(tt.status)-1] {
				t.Errorf("reply = %+v, want one of %d", r, tt.status)
			}
			if got := getStats(t, url)["sms"].Accepted; got != tt.accepted {
				t.Errorf("%d accepted, want %d", got, tt.accepted)
			}
			// The sender tries again, and now everything works.
			if r := post(t, url+"/sms", "key", sms); r.status != http.StatusOK {
				t.Errorf("repeat = %+v, want 200", r)
			}
			if got := getStats(t, url)["sms"]; got.Accepted != 1 || got.Repeats != tt.accepted {
				t.Errorf("stats = %+v, want 1 accepted and %d repeats", got, tt.accepted)
			}
		})
	}

	t.Run("never rejects what it has accepted", func(t *testing.T) {
		t.Parallel()
		url, _ := newServer(t, newDatabase(t), provider.LostAfter, provider.Rejected)
		post(t, url+"/sms", "key", sms)
		if r := post(t, url+"/sms", "key", sms); r.status != http.StatusOK {
			t.Errorf("repeat = %+v, want 200", r)
		}
	})
}

func TestRetryAfterInBothFormats(t *testing.T) {
	t.Parallel()

	url, _ := newServer(t, newDatabase(t), provider.Throttled, provider.Throttled, provider.Throttled, provider.Throttled)
	seconds, dates := 0, 0
	for i := range 4 {
		r := post(t, url+"/sms", fmt.Sprint(i), sms)
		if date, err := http.ParseTime(r.retryAfter); err == nil {
			dates++
			if wait := time.Until(date); wait <= 0 || wait > 4*time.Second {
				t.Errorf("date %q is in %v, want a few seconds", r.retryAfter, wait)
			}
		} else if r.retryAfter == "1" || r.retryAfter == "2" {
			seconds++
		} else {
			t.Errorf("Retry-After = %q, want seconds or a date", r.retryAfter)
		}
	}
	if seconds != 2 || dates != 2 {
		t.Errorf("%d times seconds and %d times a date, want both twice", seconds, dates)
	}
}

func TestRefusesBadRequests(t *testing.T) {
	t.Parallel()

	url, log := newServer(t, newDatabase(t))
	for name, tt := range map[string]struct{ path, key, body string }{
		"no key":                {"/sms", "", sms},
		"not JSON":              {"/sms", "key", "Hi"},
		"SMS without address":   {"/sms", "key", `{"text":"Hi"}`},
		"SMS without text":      {"/sms", "key", `{"to":"1"}`},
		"SMS with a subject":    {"/sms", "key", email},
		"email without subject": {"/email", "key", sms},
	} {
		if r := post(t, url+tt.path, tt.key, tt.body); r.status != http.StatusBadRequest {
			t.Errorf("%s: %+v, want 400", name, r)
		}
	}
	if got := getStats(t, url); got["sms"].Accepted+got["email"].Accepted != 0 {
		t.Errorf("stats = %+v, want nothing accepted", got)
	}
	if strings.Contains(log.String(), "Ada") || strings.Contains(log.String(), "+90000") {
		t.Errorf("log = %q, which contains a message", log)
	}
}

func TestWithoutDatabase(t *testing.T) {
	t.Parallel()

	db, err := pgxpool.New(t.Context(), "postgres://planted-user:planted-password@127.0.0.1:1/planted-db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	url, log := newServer(t, db)
	if r := post(t, url+"/sms", "key", sms); r.status != http.StatusServiceUnavailable {
		t.Errorf("reply = %+v, want 503, because the provider can't remember the key", r)
	}
	for path, want := range map[string]int{"/healthz": 200, "/readyz": 503} {
		response, err := http.Get(url + path)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("%s: status %d, want %d", path, response.StatusCode, want)
		}
	}
	if !strings.Contains(log.String(), "connection refused") || strings.Contains(log.String(), "planted") || strings.Contains(log.String(), "Ada") {
		t.Errorf("log = %q, want only the reason", log)
	}
}
