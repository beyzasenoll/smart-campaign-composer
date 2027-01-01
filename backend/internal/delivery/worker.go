// Package delivery sends the messages of started campaigns to the provider. Several workers can run at the same time,
// also on different computers. They share the messages and the limits through the database.
package delivery

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
)

// requestsAtOnce is how many requests a worker has on their way on each channel. With slow answers, it needs many to
// reach the limit.
const requestsAtOnce = 50

// Timing says how long the worker waits for what.
type Timing struct {
	RequestTimeout time.Duration
	ClaimTime      time.Duration // until another worker takes over, so it must be much longer than a request
	FirstWait      time.Duration // before the second request for a message. The next waits get longer
	LongestWait    time.Duration
	Idle           time.Duration // before looking for messages again
}

// DefaultTiming is for real use. Tests are quicker.
var DefaultTiming = Timing{
	RequestTimeout: 5 * time.Second,
	ClaimTime:      30 * time.Second,
	FirstWait:      time.Second,
	LongestWait:    time.Minute,
	Idle:           250 * time.Millisecond,
}

// Worker sends messages.
type Worker struct {
	DB       *pgxpool.Pool
	Provider string // URL
	Name     string // tells in the attempts who sent a request
	Timing   Timing
	Logger   *slog.Logger
}

// Run sends messages until the context ends. Then it waits for the requests that are on their way.
func (w *Worker) Run(ctx context.Context) {
	transport := &http.Transport{MaxIdleConnsPerHost: 2 * requestsAtOnce} // no proxy
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	q := queue{db: w.DB, worker: w.Name, claimTime: w.Timing.ClaimTime}

	var channels sync.WaitGroup
	for _, channel := range []string{"sms", "email"} {
		channels.Go(func() { w.send(ctx, q, client, channel) })
	}
	channels.Wait()
}

func (w *Worker) send(ctx context.Context, q queue, client *http.Client, channel string) {
	slots := make(chan struct{}, requestsAtOnce)
	var requests sync.WaitGroup
	defer requests.Wait()
	for {
		slots <- struct{}{} // also when stopping, because every request ends soon
		if ctx.Err() != nil {
			return
		}
		m, wait, err := q.take(ctx, channel)
		if m != nil {
			requests.Go(func() {
				defer func() { <-slots }()
				w.deliver(ctx, q, client, channel, *m)
			})
			continue
		}
		<-slots
		switch {
		case err != nil:
			w.Logger.Error("queue is not available", "channel", channel, "reason", database.Reason(err))
			wait = w.Timing.FirstWait
		case wait < 0 || wait > w.Timing.Idle:
			wait = w.Timing.Idle
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
}

// deliver sends one request and saves the result. The log never says more than numbers, because the texts and
// addresses belong to customers.
func (w *Worker) deliver(ctx context.Context, q queue, client *http.Client, channel string, m message) {
	answer := w.request(ctx, client, channel, m)
	wait := waitAfter(m.Attempt, w.Timing.FirstWait, w.Timing.LongestWait)
	pause := wait
	if answer.retryAfter != nil {
		pause = *answer.retryAfter
		wait = max(wait, pause) // even if the channel may go on at once
	}
	logger := w.Logger.With("campaign", m.CampaignID, "message", m.ID, "channel", channel, "attempt", m.Attempt, "result", string(answer.result))
	if answer.result != accepted {
		logger.Info("message not accepted", "status", answer.statusCode)
	}
	if err := q.finish(ctx, channel, m, answer, wait, pause); err != nil {
		// The claim ends by itself. Then the message is sent again with the same key.
		logger.Error("result not saved", "reason", database.Reason(err))
	}
}

// answer is what came back after a request.
type answer struct {
	result     result
	statusCode int            // 0 without an answer
	retryAfter *time.Duration // nil if the provider didn't say it, or not in a way that can be used
}

// request sends the message once.
func (w *Worker) request(ctx context.Context, client *http.Client, channel string, m message) answer {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.Timing.RequestTimeout)
	defer cancel()
	body, err := json.Marshal(struct {
		To      string  `json:"to"`
		Subject *string `json:"subject,omitzero"`
		Text    string  `json:"text"`
	}{m.Address, m.Subject, m.Body})
	if err != nil {
		return answer{result: rejected} // such as a text that isn't valid UTF-8, which PostgreSQL doesn't save
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Provider+"/"+channel, bytes.NewReader(body))
	if err != nil {
		return answer{result: unreachable}
	}
	// Go would repeat a lost request by itself if it has a key and a body that can be read again. That request would
	// count for the limit, but we wouldn't know about it.
	request.GetBody = nil
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", m.Key)

	response, err := client.Do(request)
	if err != nil {
		if opErr, ok := errors.AsType[*net.OpError](err); ok && opErr.Op == "dial" {
			return answer{result: unreachable}
		}
		return answer{result: noAnswer}
	}
	defer response.Body.Close()
	io.CopyN(io.Discard, response.Body, 10_000) // so that the connection can be used again

	code := response.StatusCode
	switch {
	case code >= 200 && code < 300:
		return answer{result: accepted, statusCode: code}
	case code == http.StatusTooManyRequests:
		throttled := answer{result: throttled, statusCode: code}
		if wait, ok := parseRetryAfter(response.Header.Get("Retry-After"), providerTime(response)); ok {
			throttled.retryAfter = &wait
		}
		return throttled
	case code >= 400 && code < 500:
		return answer{result: rejected, statusCode: code}
	default:
		return answer{result: failed, statusCode: code}
	}
}

// providerTime is the time on the provider's clock, which can differ from ours.
func providerTime(response *http.Response) time.Time {
	if date, err := http.ParseTime(response.Header.Get("Date")); err == nil {
		return date
	}
	return time.Now()
}
