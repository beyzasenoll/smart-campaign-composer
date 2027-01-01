// Package provider is a fake SMS and email provider. It sends nothing, and behaves like a real one on a bad day.
package provider

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/health"
)

const (
	perSecond = 100 // requests on each channel, also those that fail
	maxBody   = 100_000
	maxKey    = 100
)

// Fault is what goes wrong with a request.
type Fault int

// Everything that can go wrong. Without an answer, the message may have been accepted or not.
const (
	None        Fault = iota
	Error             // HTTP 500 or 503
	Throttled         // HTTP 429
	Rejected          // HTTP 422
	Lost              // the connection breaks before the message is accepted
	LostAfter         // the connection breaks after the message was accepted
	Silent            // no answer, and the message isn't accepted
	SilentAfter       // no answer, but the message was accepted
)

// Behavior decides how the provider treats each request.
type Behavior struct {
	Fault func() Fault
	Delay func() time.Duration // before an answer
}

// New returns the provider. POST /sms and /email take {"to", "subject", "text"} and need an Idempotency-Key. It
// accepts each key only once, and saves no text and no address. GET /stats says what has arrived.
func New(db *pgxpool.Pool, behavior Behavior, logger *slog.Logger) http.Handler {
	p := &provider{db: db, behavior: behavior, logger: logger}
	mux := http.NewServeMux()
	health.Handle(mux, db, logger)
	channels := map[string]*arrivals{"sms": {}, "email": {}}
	for channel, arrivals := range channels {
		mux.HandleFunc("POST /"+channel, func(w http.ResponseWriter, r *http.Request) { p.receive(w, r, channel, arrivals) })
	}
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) { p.stats(w, r, channels) })
	return mux
}

type provider struct {
	db        *pgxpool.Pool
	behavior  Behavior
	logger    *slog.Logger
	throttled atomic.Int64
}

type message struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

func (p *provider) receive(w http.ResponseWriter, r *http.Request, channel string, arrivals *arrivals) {
	if arrivals.add(time.Now()) > perSecond {
		p.throttle(w, time.Second)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	var m message
	if err != nil || json.Unmarshal(body, &m, json.RejectUnknownMembers(true)) != nil ||
		key == "" || len(key) > maxKey || m.To == "" || m.Text == "" || (m.Subject != "") != (channel == "email") {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}

	fault := p.behavior.Fault()
	time.Sleep(p.behavior.Delay())
	switch fault {
	case Error:
		writeError(w, []int{http.StatusInternalServerError, http.StatusServiceUnavailable}[rand.IntN(2)], "internal")
		return
	case Throttled:
		p.throttle(w, 1500*time.Millisecond)
		return
	case Lost:
		breakOff()
	case Silent:
		<-r.Context().Done()
		breakOff()
	}

	// The sender may be gone already, but that doesn't change what the provider does.
	id, err := p.accept(context.WithoutCancel(r.Context()), key, channel, m, fault == Rejected)
	switch {
	case errors.Is(err, errRejected):
		writeError(w, http.StatusUnprocessableEntity, "rejected")
		return
	case err != nil:
		p.logger.Error("message not accepted: database is not available", "reason", database.Reason(err))
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}
	switch fault {
	case LostAfter:
		breakOff()
	case SilentAfter:
		<-r.Context().Done()
		breakOff()
	}
	writeJSON(w, http.StatusOK, struct {
		ID string `json:"id"`
	}{id})
}

// breakOff closes the connection without an answer.
func breakOff() { panic(http.ErrAbortHandler) }

var errRejected = errors.New("rejected")

// accept saves the key of a new message, and returns the ID of the message. For a key that it knows, it returns the
// same ID again and counts the repeat, unless the content is another one. If it should reject the message, it still
// accepts a repeat, because it can't take back what it has accepted.
func (p *provider) accept(ctx context.Context, key, channel string, m message, reject bool) (string, error) {
	content, err := json.Marshal([]string{channel, m.To, m.Subject, m.Text})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(content)
	sql := `
		INSERT INTO provider_messages (key, channel, content) VALUES ($1, $2, $3)
		ON CONFLICT (key) DO UPDATE SET repeats = provider_messages.repeats + 1 WHERE provider_messages.content = $3
		RETURNING id::text`
	if reject {
		sql = "UPDATE provider_messages SET repeats = repeats + 1 WHERE key = $1 AND channel = $2 AND content = $3 RETURNING id::text"
	}
	var id string
	err = p.db.QueryRow(ctx, sql, key, channel, hash[:]).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errRejected
	}
	return id, err
}

// throttle uses both formats that Retry-After can have, in turn.
func (p *provider) throttle(w http.ResponseWriter, wait time.Duration) {
	seconds := math.Ceil(wait.Seconds())
	value := strconv.Itoa(int(seconds))
	if p.throttled.Add(1)%2 == 0 {
		// A date has no fractions of a second, so without the extra one it would be too early.
		value = time.Now().Add(wait + time.Second).UTC().Format(http.TimeFormat)
	}
	w.Header().Set("Retry-After", value)
	writeError(w, http.StatusTooManyRequests, "too_many_requests")
}

// arrivals remembers when requests arrived in the last second.
type arrivals struct {
	mu    sync.Mutex
	times []time.Time
	total int
	most  int
}

// add returns how many requests have arrived in the last second, with this one.
func (a *arrivals) add(now time.Time) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	for len(a.times) > 0 && now.Sub(a.times[0]) >= time.Second {
		a.times = a.times[1:]
	}
	a.times = append(a.times, now)
	a.total++
	a.most = max(a.most, len(a.times))
	return len(a.times)
}

type channelStats struct {
	Requests        int `json:"requests"`        // since the provider was started
	MostInOneSecond int `json:"mostInOneSecond"` // in any second since then
	Accepted        int `json:"accepted"`        // different messages, ever
	Repeats         int `json:"repeats"`         // of accepted messages, ever
}

func (p *provider) stats(w http.ResponseWriter, r *http.Request, channels map[string]*arrivals) {
	all := map[string]channelStats{}
	for channel, arrivals := range channels {
		var s channelStats
		if err := p.db.QueryRow(r.Context(), "SELECT count(*), coalesce(sum(repeats), 0) FROM provider_messages WHERE channel = $1", channel).
			Scan(&s.Accepted, &s.Repeats); err != nil {
			p.logger.Error("no stats: database is not available", "reason", database.Reason(err))
			writeError(w, http.StatusServiceUnavailable, "internal")
			return
		}
		arrivals.mu.Lock()
		s.Requests, s.MostInOneSecond = arrivals.total, arrivals.most
		arrivals.mu.Unlock()
		all[channel] = s
	}
	writeJSON(w, http.StatusOK, all)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
	}{code})
}

// writeJSON ignores errors, because they only mean that the client is gone.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.MarshalWrite(w, body, json.Deterministic(true))
}
