//go:build integration

package delivery_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/delivery"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

// quick has short waits between requests. But a request and a claim may take as long as in real use, because on a busy
// computer everything can be slow. Tests that need the end of a claim don't wait for it, see endClaim.
var quick = delivery.Timing{
	RequestTimeout: delivery.DefaultTiming.RequestTimeout,
	ClaimTime:      delivery.DefaultTiming.ClaimTime,
	FirstWait:      10 * time.Millisecond,
	LongestWait:    40 * time.Millisecond,
	Idle:           5 * time.Millisecond,
}

const soon = 2 * time.Minute // until a test gives up, much longer than it should take

func connect(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	db, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

// newQueue creates a database with a started campaign and this many people, who get an SMS, an email or both.
func newQueue(t *testing.T, people int, channels ...string) *pgxpool.Pool {
	t.Helper()
	db := connect(t, testdb.ConnectWithTables(t).Config().ConnString())
	exec(t, db, `
		INSERT INTO users (id, first_name, last_name, city, signup_date, sms_consent, phone, email_consent, email)
		SELECT n, 'Ada', 'A', 'Istanbul', '2025-01-01', true, '+90' || n, true, n || '@example.com' FROM generate_series(1, $1::int) n`, people)
	addCampaign(t, db, "now()", channels...)
	return db
}

func addCampaign(t *testing.T, db *pgxpool.Pool, dueAt string, channels ...string) {
	t.Helper()
	exec(t, db, `
		WITH c AS (
			INSERT INTO campaigns (brief, audience, audience_at, sms, subject, body, recipients, approved_at)
			VALUES ('brief', '{}', now(), 'sms', 'subject', 'body', '', now()) RETURNING id)
		INSERT INTO messages (campaign_id, user_id, channel, address, subject, body, next_attempt_at)
		SELECT c.id, u.id, channel, CASE channel WHEN 'sms' THEN phone ELSE email END,
		       CASE channel WHEN 'email' THEN 'News for Ada' END, 'Hi Ada', `+dueAt+`
		FROM c, users u, unnest($1::text[]) channel ORDER BY u.id`, channels)
}

func exec(t *testing.T, db *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func number(t *testing.T, db *pgxpool.Pool, sql string, args ...any) (n int) {
	t.Helper()
	if err := db.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// history is the status of a person's message and the results of its requests, like "sent: error accepted". A
// request without a result is "?".
func history(t *testing.T, db *pgxpool.Pool, user int, channel string) (s string) {
	t.Helper()
	if err := db.QueryRow(t.Context(), `
		SELECT status || ':' || coalesce((SELECT string_agg(' ' || coalesce(result, '?'), '' ORDER BY number) FROM attempts WHERE message_id = m.id), '')
		FROM messages m WHERE user_id = $1 AND channel = $2`, user, channel).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(soon); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long until %s", what)
		}
	}
}

func waitUntilDone(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	waitUntil(t, "no message is waiting", func() bool {
		return number(t, db, "SELECT count(*) FROM messages WHERE status = 'waiting'") == 0
	})
}

// startWorker runs a worker until the test ends or calls the returned function, which waits until it has stopped.
func startWorker(t *testing.T, db *pgxpool.Pool, name, provider string, timing delivery.Timing) (stop func(), log *safeBuffer) {
	t.Helper()
	log = &safeBuffer{}
	worker := &delivery.Worker{DB: db, Provider: provider, Name: name, Timing: timing, Logger: slog.New(slog.NewTextHandler(log, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		worker.Run(ctx)
		close(stopped)
	}()
	stop = func() {
		cancel()
		<-stopped
	}
	t.Cleanup(stop)
	return stop, log
}

type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// request is what the provider got.
type request struct {
	channel, key, to string
	at               time.Time
}

type fakeProvider struct {
	URL      string
	mu       sync.Mutex
	requests []request
}

// newProvider starts a provider that answers with this function. It gets the number of requests so far with the same
// key, beginning with 1.
func newProvider(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, n int)) *fakeProvider {
	t.Helper()
	p := &fakeProvider{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m struct{ To, Subject, Text string }
		if err := json.Unmarshal(body, &m, json.MatchCaseInsensitiveNames(true)); err != nil || m.Text != "Hi Ada" || r.Method != http.MethodPost {
			t.Errorf("%s with %s: %v", r.Method, body, err)
		}
		channel := strings.TrimPrefix(r.URL.Path, "/")
		if want := map[string]string{"email": "News for Ada"}[channel]; m.Subject != want {
			t.Errorf("subject of %s = %q, want %q", channel, m.Subject, want)
		}
		p.mu.Lock()
		p.requests = append(p.requests, request{channel, r.Header.Get("Idempotency-Key"), m.To, time.Now()})
		n := 0
		for _, earlier := range p.requests {
			if earlier.key == r.Header.Get("Idempotency-Key") {
				n++
			}
		}
		p.mu.Unlock()
		answer(w, r, n)
	}))
	p.URL = server.URL
	t.Cleanup(server.Close)
	return p
}

func (p *fakeProvider) got() []request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.requests)
}

func accept(w http.ResponseWriter, _ *http.Request, _ int) { fmt.Fprint(w, `{"id":"1"}`) }

// answers gives these answers to the requests for a message in turn, and then accepts it.
func answers(list ...http.HandlerFunc) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, r *http.Request, n int) {
		if n <= len(list) {
			list[n-1](w, r)
			return
		}
		accept(w, r, n)
	}
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func lost(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

func silent(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

// slow takes as long as the slowest answers of the mock provider.
func slow(w http.ResponseWriter, r *http.Request) {
	time.Sleep(3 * time.Second)
	accept(w, r, 1)
}

func TestTwoWorkersSendEachMessageOnce(t *testing.T) {
	t.Parallel()

	db := newQueue(t, 40, "sms", "email")
	addCampaign(t, db, "NULL", "sms", "email") // approved, but not started
	provider := newProvider(t, func(w http.ResponseWriter, r *http.Request, n int) {
		time.Sleep(50 * time.Millisecond) // so that several are on their way at the same time
		accept(w, r, n)
	})
	startWorker(t, db, "a", provider.URL, quick)
	startWorker(t, db, "b", provider.URL, quick)
	waitUntil(t, "the started campaign is done", func() bool {
		return number(t, db, "SELECT count(*) FROM messages WHERE campaign_id = 1 AND status <> 'sent'") == 0
	})

	requests := provider.got()
	keys := map[string]bool{}
	for _, r := range requests {
		keys[r.key] = true
		if (r.channel == "sms") != strings.HasPrefix(r.to, "+90") {
			t.Errorf("%s was sent to %s", r.channel, r.to)
		}
	}
	if len(requests) != 80 || len(keys) != 80 {
		t.Errorf("%d requests with %d keys, want 80 with 80", len(requests), len(keys))
	}
	if n := number(t, db, "SELECT count(DISTINCT worker) FROM attempts"); n != 2 {
		t.Errorf("%d workers sent something, want 2", n)
	}
	if n := number(t, db, "SELECT count(*) FROM messages WHERE campaign_id = 2 AND (status <> 'waiting' OR attempts > 0)"); n != 0 {
		t.Errorf("%d messages were touched in a campaign that wasn't started", n)
	}
}

func TestResults(t *testing.T) {
	t.Parallel()

	repeat := func(h http.HandlerFunc, times int) []http.HandlerFunc {
		return slices.Repeat([]http.HandlerFunc{h}, times)
	}
	for name, tt := range map[string]struct {
		answers []http.HandlerFunc
		want    string
	}{
		"accepted":             {nil, "sent: accepted"},
		"slow":                 {[]http.HandlerFunc{slow}, "sent: accepted"},
		"server error":         {[]http.HandlerFunc{status(500), status(503)}, "sent: error error accepted"},
		"connection lost":      {[]http.HandlerFunc{lost}, "sent: no_answer accepted"},
		"no answer in time":    {[]http.HandlerFunc{silent}, "sent: no_answer accepted"},
		"rejected":             {[]http.HandlerFunc{status(422)}, "failed: rejected"},
		"wrong request":        {[]http.HandlerFunc{status(400)}, "failed: rejected"},
		"redirect":             {[]http.HandlerFunc{func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/sms", http.StatusFound) }}, "sent: error accepted"},
		"rejected after error": {[]http.HandlerFunc{status(500), status(422)}, "failed: error rejected"},
		"rejected after loss":  {[]http.HandlerFunc{lost, status(422)}, "unknown: no_answer rejected"},
		"always errors":        {repeat(status(500), 20), "failed:" + strings.Repeat(" error", 8)},
		"always lost":          {repeat(lost, 20), "unknown:" + strings.Repeat(" no_answer", 8)},
		"lost once":            {append([]http.HandlerFunc{lost}, repeat(status(500), 20)...), "unknown: no_answer" + strings.Repeat(" error", 7)},
		"sent with the last":   {repeat(status(500), 7), "sent:" + strings.Repeat(" error", 7) + " accepted"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := newQueue(t, 1, "sms")
			provider := newProvider(t, answers(tt.answers...))
			timing := quick
			if name == "no answer in time" {
				timing.RequestTimeout = 2 * time.Second
			}
			startWorker(t, db, "a", provider.URL, timing)
			waitUntilDone(t, db)
			time.Sleep(3 * quick.LongestWait) // nothing may come after the end
			if got := history(t, db, 1, "sms"); got != tt.want {
				t.Errorf("history = %q, want %q", got, tt.want)
			}
			requests := provider.got()
			if want := strings.Count(tt.want, " "); len(requests) != want {
				t.Errorf("the provider got %d requests, want %d", len(requests), want)
			}
			for _, r := range requests {
				if r.key != requests[0].key || r.key == "" {
					t.Errorf("key = %q after %q, want the same one", r.key, requests[0].key)
				}
			}
		})
	}
}

// Go repeats a request by itself if an open connection breaks that was used before. Such a repeat would not count for
// the limits.
func TestNoHiddenRepeats(t *testing.T) {
	t.Parallel()

	db := newQueue(t, 5, "sms")
	var total atomic.Int32
	provider := newProvider(t, func(w http.ResponseWriter, r *http.Request, n int) {
		if total.Add(1) > 1 && n == 1 {
			lost(w, r)
		}
		accept(w, r, n)
	})
	timing := quick
	timing.FirstWait, timing.LongestWait = 300*time.Millisecond, 300*time.Millisecond
	startWorker(t, db, "a", provider.URL, timing)
	waitUntilDone(t, db)
	if attempts, requests := number(t, db, "SELECT sum(attempts) FROM messages"), len(provider.got()); attempts != 9 || requests != 9 {
		t.Errorf("%d attempts and %d requests, want 9 of both", attempts, requests)
	}
}

// If nobody listens, the message was certainly not accepted.
func TestProviderIsDown(t *testing.T) {
	t.Parallel()

	db := newQueue(t, 1, "sms")
	server := httptest.NewServer(nil)
	server.Close()
	startWorker(t, db, "a", server.URL, quick)
	waitUntilDone(t, db)
	if got, want := history(t, db, 1, "sms"), "failed:"+strings.Repeat(" unreachable", 8); got != want {
		t.Errorf("history = %q, want %q", got, want)
	}
}

func TestWaitsGrow(t *testing.T) {
	t.Parallel()

	timing := quick
	timing.FirstWait, timing.LongestWait = 50*time.Millisecond, 200*time.Millisecond
	db := newQueue(t, 1, "sms")
	provider := newProvider(t, answers(slices.Repeat([]http.HandlerFunc{status(500)}, 4)...))
	startWorker(t, db, "a", provider.URL, timing)
	waitUntilDone(t, db)
	requests := provider.got()
	for i, want := range []time.Duration{50, 100, 200, 200} {
		want *= time.Millisecond
		if wait := requests[i+1].at.Sub(requests[i].at); wait < want*8/10-time.Millisecond {
			t.Errorf("wait %d = %v, want about %v", i+1, wait, want)
		}
	}
}

// pause is how long the channel was paused after the first 429.
func pause(t *testing.T, db *pgxpool.Pool) time.Duration {
	t.Helper()
	return time.Duration(number(t, db, `
		SELECT (1000 * extract(epoch FROM (SELECT paused_until FROM channels WHERE name = 'sms') - min(finished_at)))::int
		FROM attempts WHERE result = 'throttled'`)) * time.Millisecond
}

func TestThrottled(t *testing.T) {
	t.Parallel()

	throttle := func(header func() string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			if value := header(); value != "" {
				w.Header().Set("Retry-After", value)
			}
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}
	fixed := func(value string) func() string { return func() string { return value } }
	for name, tt := range map[string]struct {
		header            func() string
		shortest, longest time.Duration
	}{
		"seconds": {fixed("2"), 1990 * time.Millisecond, 2 * time.Second},
		// A date has no fractions of a second, so it can be up to a second earlier.
		"date":             {func() string { return time.Now().Add(2 * time.Second).UTC().Format(http.TimeFormat) }, 500 * time.Millisecond, 2 * time.Second},
		"date in the past": {fixed("Mon, 01 Jan 2001 00:00:00 GMT"), -time.Minute, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := newQueue(t, 3, "sms", "email")
			var once sync.Once
			provider := newProvider(t, func(w http.ResponseWriter, r *http.Request, n int) {
				first := false
				if r.URL.Path == "/sms" {
					once.Do(func() { first = true })
				}
				if first {
					throttle(tt.header)(w, r)
					return
				}
				accept(w, r, n)
			})
			exec(t, db, "UPDATE messages SET next_attempt_at = 'infinity' WHERE channel = 'sms' AND user_id > 1")
			startWorker(t, db, "a", provider.URL, quick)
			startWorker(t, db, "b", provider.URL, quick)
			waitUntil(t, "the 429 is saved", func() bool {
				return number(t, db, "SELECT count(*) FROM attempts WHERE result = 'throttled'") == 1
			})
			exec(t, db, "UPDATE messages SET next_attempt_at = now() WHERE next_attempt_at = 'infinity'")
			waitUntilDone(t, db)

			var sms, email []request
			for _, r := range provider.got() {
				if r.channel == "sms" {
					sms = append(sms, r)
				} else {
					email = append(email, r)
				}
			}
			if len(sms) != 4 || len(email) != 3 {
				t.Fatalf("%d SMS and %d emails, want 4 and 3", len(sms), len(email))
			}
			pause := pause(t, db)
			if pause < tt.shortest || pause > tt.longest {
				t.Errorf("the channel was paused for %v, want %v to %v", pause, tt.shortest, tt.longest)
			}
			if wait := sms[1].at.Sub(sms[0].at); wait < pause {
				t.Errorf("the next SMS came after %v, during the pause of %v", wait, pause)
			}
			if pause > 0 && email[2].at.After(sms[1].at) {
				t.Error("the last email came after the pause, want that emails go on")
			}
			if got := history(t, db, 1, "sms"); got != "sent: throttled accepted" {
				t.Errorf("history = %q", got)
			}
		})
	}

	for name, header := range map[string]string{"missing": "", "unreadable": "soon", "negative": "-5"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			timing := quick
			timing.FirstWait, timing.LongestWait = 300*time.Millisecond, time.Second
			db := newQueue(t, 1, "sms")
			provider := newProvider(t, answers(throttle(fixed(header))))
			startWorker(t, db, "a", provider.URL, timing)
			waitUntilDone(t, db)
			requests := provider.got()
			if pause := pause(t, db); pause < 230*time.Millisecond || pause > 360*time.Millisecond {
				t.Errorf("the channel was paused for %v, want about 300ms", pause)
			}
			if wait := requests[1].at.Sub(requests[0].at); wait < 240*time.Millisecond {
				t.Errorf("the repeat came after %v, want about 300ms", wait)
			}
		})
	}

	t.Run("always", func(t *testing.T) {
		t.Parallel()
		db := newQueue(t, 1, "sms")
		provider := newProvider(t, answers(slices.Repeat([]http.HandlerFunc{throttle(fixed("0"))}, 20)...))
		startWorker(t, db, "a", provider.URL, quick)
		waitUntilDone(t, db)
		if got, want := history(t, db, 1, "sms"), "failed:"+strings.Repeat(" throttled", 8); got != want {
			t.Errorf("history = %q, want %q", got, want)
		}
	})

	t.Run("a shorter pause doesn't replace a longer one", func(t *testing.T) {
		t.Parallel()
		db := newQueue(t, 2, "sms")
		var arrived sync.WaitGroup
		arrived.Add(2)
		provider := newProvider(t, func(w http.ResponseWriter, r *http.Request, n int) {
			if n > 1 {
				accept(w, r, n)
				return
			}
			arrived.Done()
			arrived.Wait() // both are on their way
			if r.Header.Get("Idempotency-Key") == "00000000-0000-0000-0000-000000000001" {
				throttle(fixed("2"))(w, r)
				return
			}
			time.Sleep(100 * time.Millisecond)
			throttle(fixed("1"))(w, r)
		})
		exec(t, db, "UPDATE messages SET key = '00000000-0000-0000-0000-000000000001' WHERE user_id = 1")
		startWorker(t, db, "a", provider.URL, quick)
		waitUntilDone(t, db)
		requests := provider.got()
		if pause := requests[2].at.Sub(requests[0].at); pause < 2*time.Second {
			t.Errorf("the next request came after %v, want 2s", pause)
		}
	})
}

// The provider may allow the next request at once. But a message that is repeated without a wait would use up all its
// requests in a moment.
func TestThrottledMessagesWaitLonger(t *testing.T) {
	t.Parallel()

	timing := quick
	timing.FirstWait, timing.LongestWait = 100*time.Millisecond, 400*time.Millisecond
	for name, header := range map[string]string{"zero": "0", "date in the past": "Mon, 01 Jan 2001 00:00:00 GMT"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := newQueue(t, 1, "sms")
			provider := newProvider(t, answers(slices.Repeat([]http.HandlerFunc{func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", header)
				w.WriteHeader(http.StatusTooManyRequests)
			}}, 4)...))
			startWorker(t, db, "a", provider.URL, timing)
			waitUntilDone(t, db)
			if n := number(t, db, `
				SELECT count(*) FROM channels WHERE paused_until > (SELECT max(finished_at) FROM attempts WHERE result = 'throttled')`); n != 0 {
				t.Error("the channel was paused too, want that only the message waits")
			}
			requests := provider.got()
			for i, want := range []time.Duration{100, 200, 400, 400} {
				want *= time.Millisecond
				if wait := requests[i+1].at.Sub(requests[i].at); wait < want*8/10-time.Millisecond {
					t.Errorf("wait %d = %v, want about %v", i+1, wait, want)
				}
			}
			if got, want := history(t, db, 1, "sms"), "sent:"+strings.Repeat(" throttled", 4)+" accepted"; got != want {
				t.Errorf("history = %q, want %q", got, want)
			}
		})
	}
}

// Only the provider's own clock says how long it is until a date.
func TestRetryAfterWithAnotherClock(t *testing.T) {
	t.Parallel()

	for name, difference := range map[string]time.Duration{"ahead of ours": time.Hour, "behind ours": -time.Hour} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := newQueue(t, 1, "sms")
			provider := newProvider(t, answers(func(w http.ResponseWriter, _ *http.Request) {
				now := time.Now().Add(difference).UTC()
				w.Header().Set("Date", now.Format(http.TimeFormat))
				w.Header().Set("Retry-After", now.Add(time.Second).Format(http.TimeFormat))
				w.WriteHeader(http.StatusTooManyRequests)
			}))
			startWorker(t, db, "a", provider.URL, quick)
			waitUntil(t, "the 429 is saved", func() bool {
				return number(t, db, "SELECT count(*) FROM attempts WHERE result = 'throttled'") == 1
			})
			if pause := pause(t, db); pause != time.Second {
				t.Fatalf("the channel was paused for %v, want 1s", pause)
			}
			waitUntilDone(t, db)
			if requests := provider.got(); requests[1].at.Sub(requests[0].at) < time.Second {
				t.Errorf("the repeat came after %v, want 1s", requests[1].at.Sub(requests[0].at))
			}
		})
	}
}

func TestConsent(t *testing.T) {
	t.Parallel()

	withdraw := func(t *testing.T, db *pgxpool.Pool) {
		if _, err := db.Exec(context.Background(), "UPDATE users SET sms_consent = false WHERE id = 1"); err != nil {
			t.Error(err)
		}
	}

	t.Run("before the first request", func(t *testing.T) {
		t.Parallel()
		db := newQueue(t, 2, "sms", "email")
		withdraw(t, db)
		exec(t, db, "UPDATE users SET email_consent = false WHERE id = 2")
		provider := newProvider(t, accept)
		startWorker(t, db, "a", provider.URL, quick)
		waitUntilDone(t, db)
		for _, want := range []struct {
			user             int
			channel, history string
		}{{1, "sms", "skipped:"}, {1, "email", "sent: accepted"}, {2, "sms", "sent: accepted"}, {2, "email", "skipped:"}} {
			if got := history(t, db, want.user, want.channel); got != want.history {
				t.Errorf("%s to user %d = %q, want %q", want.channel, want.user, got, want.history)
			}
		}
		if n := len(provider.got()); n != 2 {
			t.Errorf("%d requests, want 2", n)
		}
	})

	for name, tt := range map[string]struct {
		first http.HandlerFunc
		want  string
	}{
		"before a repeat":                {status(500), "skipped: error"},
		"after an unknown first request": {lost, "unknown: no_answer"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := newQueue(t, 1, "sms")
			provider := newProvider(t, answers(func(w http.ResponseWriter, r *http.Request) {
				withdraw(t, db)
				tt.first(w, r)
			}))
			startWorker(t, db, "a", provider.URL, quick)
			waitUntilDone(t, db)
			if got := history(t, db, 1, "sms"); got != tt.want || len(provider.got()) != 1 {
				t.Errorf("history = %q with %d requests, want %q with 1", got, len(provider.got()), tt.want)
			}
		})
	}
}

func TestStoppedWorkerFinishesItsRequests(t *testing.T) {
	t.Parallel()

	const people = 200 // more than 2 seconds of work, so the worker is stopped in the middle of it
	db := newQueue(t, people, "sms")
	provider := newProvider(t, func(w http.ResponseWriter, r *http.Request, n int) {
		time.Sleep(200 * time.Millisecond)
		accept(w, r, n)
	})
	stop, _ := startWorker(t, db, "a", provider.URL, quick)
	waitUntil(t, "some requests are on their way", func() bool { return len(provider.got()) >= 5 })
	stop()

	sent := number(t, db, "SELECT count(*) FROM messages WHERE status = 'sent'")
	if requests := len(provider.got()); sent != requests || sent == people {
		t.Errorf("%d messages are sent after %d requests, want as many, but not all %d", sent, requests, people)
	}
	if n := number(t, db, "SELECT count(*) FROM attempts WHERE result IS NULL"); n != 0 {
		t.Errorf("%d requests have no result, want 0", n)
	}
	startWorker(t, db, "b", provider.URL, quick)
	waitUntilDone(t, db)
	if n := len(provider.got()); n != people {
		t.Errorf("%d requests after the next worker, want %d", n, people)
	}
}

// patient lets a request hang until another one has taken over, however long that takes on a busy computer.
var patient = delivery.Timing{
	RequestTimeout: soon,
	ClaimTime:      quick.ClaimTime,
	FirstWait:      quick.FirstWait,
	LongestWait:    quick.LongestWait,
	Idle:           quick.Idle,
}

// after answers once the channel is closed.
func after(closed <-chan struct{}, answer http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-closed:
			answer(w, r)
		case <-r.Context().Done(): // the test has failed
		}
	}
}

// crash leaves a message as a worker does that died during a request.
func crash(t *testing.T, db *pgxpool.Pool, attempts int, claim string) {
	t.Helper()
	exec(t, db, "UPDATE messages SET attempts = $1, next_attempt_at = now() + $2::interval WHERE user_id = 1", attempts, claim)
	exec(t, db, "INSERT INTO attempts (message_id, number, worker, started_at) SELECT id, $1, 'dead', now() FROM messages WHERE user_id = 1", attempts)
}

// endClaim waits until the worker has sent its first request, and then ends the claim, as if the worker was silent for
// that long. It also checks how long the claim would have been.
func endClaim(t *testing.T, db *pgxpool.Pool, provider *fakeProvider) {
	t.Helper()
	waitUntil(t, "the first request arrives", func() bool { return len(provider.got()) == 1 })
	claim := number(t, db, `
		SELECT round(extract(epoch FROM next_attempt_at - started_at))::int FROM messages JOIN attempts ON message_id = id`)
	if want := int(quick.ClaimTime.Seconds()); claim != want {
		t.Errorf("the claim is %d seconds long, want %d", claim, want)
	}
	exec(t, db, "UPDATE messages SET next_attempt_at = now()")
}

func TestTakeover(t *testing.T) {
	t.Parallel()

	t.Run("only after the claim is over", func(t *testing.T) {
		t.Parallel()
		db := newQueue(t, 1, "sms")
		crash(t, db, 1, "500 ms")
		var end time.Time
		if err := db.QueryRow(t.Context(), "SELECT next_attempt_at FROM messages").Scan(&end); err != nil {
			t.Fatal(err)
		}
		provider := newProvider(t, accept)
		startWorker(t, db, "b", provider.URL, quick)
		waitUntilDone(t, db)
		if got, want := history(t, db, 1, "sms"), "sent: no_answer accepted"; got != want {
			t.Errorf("history = %q, want %q", got, want)
		}
		if n := number(t, db, "SELECT count(*) FROM attempts WHERE worker = 'b' AND started_at >= $1", end); n != 1 {
			t.Error("taken over before the claim was over")
		}
	})

	t.Run("no request left", func(t *testing.T) {
		t.Parallel()
		db := newQueue(t, 1, "sms")
		crash(t, db, 8, "0 ms")
		provider := newProvider(t, accept)
		startWorker(t, db, "b", provider.URL, quick)
		waitUntilDone(t, db)
		if got, n := history(t, db, 1, "sms"), len(provider.got()); got != "unknown: no_answer" || n != 0 {
			t.Errorf("history = %q with %d requests, want unknown with 0", got, n)
		}
	})

	t.Run("a late error doesn't cause another request", func(t *testing.T) {
		t.Parallel()
		db := newQueue(t, 1, "sms")
		takenOver := make(chan struct{})
		provider := newProvider(t, answers(
			after(takenOver, status(500)),
			func(w http.ResponseWriter, r *http.Request) {
				close(takenOver)
				time.Sleep(200 * time.Millisecond)
				accept(w, r, 2)
			},
		))
		startWorker(t, db, "a", provider.URL, patient)
		endClaim(t, db, provider)
		waitUntilDone(t, db)
		if got, n := history(t, db, 1, "sms"), len(provider.got()); got != "sent: error accepted" || n != 2 {
			t.Errorf("history = %q with %d requests, want 2", got, n)
		}
	})

	// A worker that hangs can wake up after another one has taken over.
	for name, tt := range map[string]struct {
		late   http.HandlerFunc
		second http.HandlerFunc
		want   string
	}{
		"a late error doesn't replace sent":  {status(500), status(200), "sent: error accepted"},
		"a late success counts after failed": {status(200), status(422), "sent: accepted rejected"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := newQueue(t, 1, "sms")
			takenOver := make(chan struct{})
			provider := newProvider(t, answers(after(takenOver, tt.late), tt.second))
			startWorker(t, db, "a", provider.URL, patient)
			endClaim(t, db, provider)
			waitUntil(t, "the second request is finished", func() bool {
				return number(t, db, "SELECT count(*) FROM attempts WHERE number = 2 AND result IS NOT NULL") == 1
			})
			close(takenOver)
			waitUntil(t, "the late result is saved", func() bool { return history(t, db, 1, "sms") == tt.want })
			time.Sleep(50 * time.Millisecond)
			if got := history(t, db, 1, "sms"); got != tt.want || len(provider.got()) != 2 {
				t.Errorf("history = %q with %d requests, want %q with 2", got, len(provider.got()), tt.want)
			}
		})
	}
}

// Otherwise everyone who hasn't had a first request yet would come before a repeat, which can take minutes in a big
// campaign.
func TestRepeatsComeFirst(t *testing.T) {
	t.Parallel()

	db := newQueue(t, 30, "sms")
	exec(t, db, "UPDATE messages SET next_attempt_at = now() - interval '1 minute'")
	crash(t, db, 1, "0 ms")
	startWorker(t, db, "b", newProvider(t, accept).URL, quick)
	waitUntilDone(t, db)
	if n := number(t, db, `
		SELECT count(*) FROM attempts WHERE worker = 'b' AND started_at < (SELECT started_at FROM attempts WHERE number = 2)`); n != 0 {
		t.Errorf("the repeat came after %d other messages, want it first", n)
	}
}

// The provider accepts a message while the database is away, so the worker can't save that.
func TestDatabaseIsAway(t *testing.T) {
	t.Parallel()

	db := newQueue(t, 1, "sms")
	proxy, url := testdb.NewProxy(t, db.Config().ConnString())
	provider := newProvider(t, answers(func(w http.ResponseWriter, r *http.Request) {
		proxy.Refuse()
		accept(w, r, 1)
	}))
	_, log := startWorker(t, connect(t, url), "a", provider.URL, quick)
	waitUntil(t, "the worker notices", func() bool { return strings.Contains(log.String(), "result not saved") })
	proxy.Accept()
	endClaim(t, db, provider)
	waitUntilDone(t, db)
	requests := provider.got()
	if got := history(t, db, 1, "sms"); got != "sent: no_answer accepted" || len(requests) != 2 || requests[0].key != requests[1].key {
		t.Errorf("history = %q with %d requests, want a repeat with the same key", got, len(requests))
	}
	config := db.Config().ConnConfig
	checkLog(t, log.String(), config.Database, config.Password+"@", url)
}

func TestLogHasNoCustomerData(t *testing.T) {
	t.Parallel()

	db := newQueue(t, 2, "sms", "email")
	provider := newProvider(t, answers(lost, status(500), status(422)))
	_, log := startWorker(t, db, "a", provider.URL, quick)
	waitUntilDone(t, db)
	waitUntil(t, "the log is written", func() bool { return strings.Count(log.String(), "result=rejected") == 4 })
	checkLog(t, log.String(), provider.URL, strings.TrimPrefix(provider.URL, "http://"))
}

func checkLog(t *testing.T, log string, secrets ...string) {
	t.Helper()
	for _, secret := range append(secrets, "Ada", "Hi", "News", "+90", "@example.com") {
		if strings.Contains(log, secret) {
			t.Errorf("the log contains %q:\n%s", secret, log)
		}
	}
}
