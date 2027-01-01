//go:build integration

package api_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

func TestReadyzFollowsDatabase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		breakIt    func(*testdb.Proxy)
		repair     func(*testdb.Proxy)
		wantReason string
	}{
		{"stopped", (*testdb.Proxy).Refuse, (*testdb.Proxy).Accept, "connection refused"},
		{"frozen", (*testdb.Proxy).Freeze, (*testdb.Proxy).Thaw, "no answer in time"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			proxy, databaseURL := testdb.NewProxy(t, testdb.New(t))
			handler, log := newHandler(t, databaseURL)
			waitUntilReady(t, handler)
			log.Reset() // a slow start may have logged failures too

			tt.breakIt(proxy)
			// One check uses the connection that is already open, the others need more than the pool
			// has. Failed checks must not use up the pool and delay the recovery.
			var checks sync.WaitGroup
			for range 20 {
				checks.Go(func() {
					start := time.Now()
					rec := get(handler, "/readyz")
					if took := time.Since(start); took >= 2*time.Second {
						t.Errorf("answer took %s, want less than 2s", took)
					}
					checkResponse(t, rec, http.StatusServiceUnavailable, `{"status":"unavailable"}`)
				})
			}
			checks.Wait()
			checkLog(t, log, tt.wantReason)

			tt.repair(proxy)
			back := time.Now()
			waitUntilReady(t, handler)
			if took := time.Since(back); took > 10*time.Second {
				t.Errorf("ready %s after the database was back, want at most 10s", took)
			}
		})
	}
}

// After a network failure, the old connections may never get an answer. Attempts to connect that hang
// must not keep the pool full after the database is back.
func TestReadyzRecoversFromHangingConnections(t *testing.T) {
	t.Parallel()

	proxy, databaseURL := testdb.NewProxy(t, testdb.New(t))
	handler, _ := newHandler(t, databaseURL)
	t.Cleanup(proxy.Thaw) // before the pool closes, which waits for the connections to end
	waitUntilReady(t, handler)

	proxy.Freeze()
	var checks sync.WaitGroup
	for range 20 {
		checks.Go(func() { get(handler, "/readyz") })
	}
	checks.Wait()
	proxy.ThawNew()
	back := time.Now()
	waitUntilReady(t, handler)
	if took := time.Since(back); took > 10*time.Second {
		t.Errorf("ready %s after the database was back, want at most 10s", took)
	}
}

func TestReadyzWithWrongPassword(t *testing.T) {
	t.Parallel()

	u, err := url.Parse(testdb.New(t))
	if err != nil {
		t.Fatalf("parse database URL: %v", err)
	}
	u.User = url.UserPassword("planted-user", "planted-password")

	handler, log := newHandler(t, u.String())
	const wrongPassword = "28P01"
	waitFor(t, "the database refuses the password", func() bool {
		checkResponse(t, get(handler, "/readyz"), http.StatusServiceUnavailable, `{"status":"unavailable"}`)
		return strings.Contains(log.String(), wrongPassword)
	})
	checkLog(t, log, wrongPassword)
}

func TestHealthzAnswersWhileReadyzWaits(t *testing.T) {
	t.Parallel()

	proxy, databaseURL := testdb.NewProxy(t, testdb.New(t))
	db := newPool(t, databaseURL)
	t.Cleanup(proxy.Thaw) // before the pool closes, which waits for the connections to end
	handler, _ := newHandlerForPool(db)
	waitUntilReady(t, handler)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client := &http.Client{Timeout: 5 * time.Second}
	proxy.Freeze()
	readyz := make(chan int, 1) // receives exactly one status, or 0 if the request failed
	go func() {
		resp, err := client.Get(server.URL + "/readyz")
		if err != nil {
			readyz <- 0
			return
		}
		resp.Body.Close()
		readyz <- resp.StatusCode
	}()
	for deadline := time.Now().Add(5 * time.Second); db.Stat().AcquiredConns() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("/readyz never used the database")
		}
		time.Sleep(time.Millisecond)
	}

	start := time.Now()
	resp, err := client.Get(server.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	resp.Body.Close()
	took := time.Since(start)

	select {
	case <-readyz:
		// Stop here, because there is no second status to read below.
		t.Fatalf("/readyz finished before /healthz answered, which took %s", took)
	default:
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("/healthz status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if took > 200*time.Millisecond {
		t.Errorf("/healthz took %s, want an immediate answer", took)
	}
	select {
	case got := <-readyz:
		if got != http.StatusServiceUnavailable {
			t.Errorf("/readyz status = %d, want %d", got, http.StatusServiceUnavailable)
		}
	case <-time.After(5 * time.Second):
		t.Error("/readyz didn't answer within 5s")
	}
}

// waitUntilReady asks /readyz until the database can be used. One attempt isn't enough: /readyz waits
// only a second for the database, and opening a connection can take longer on a busy computer.
func waitUntilReady(t *testing.T, handler http.Handler) {
	t.Helper()

	var rec *httptest.ResponseRecorder
	waitFor(t, "/readyz reports that the database can be used", func() bool {
		rec = get(handler, "/readyz")
		return rec.Code == http.StatusOK
	})
	checkResponse(t, rec, http.StatusOK, `{"status":"ok"}`)
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()

	const limit = time.Minute
	for start := time.Now(); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Since(start) > limit {
			t.Fatalf("waited %s, but it never happened that %s", limit, what)
		}
	}
}
