package delivery

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// perSecond is how many requests all workers together send on one channel. The provider allows 100, but delays in
	// the network can push requests closer together.
	perSecond = 95

	maxAttempts = 8 // requests for one message, whatever the reason for repeating it

	queueTimeout = 5 * time.Second // for one visit to the database
)

// result is how a request ended.
type result string

const (
	accepted    result = "accepted"
	rejected    result = "rejected"    // repeating it would not help
	throttled   result = "throttled"   // HTTP 429
	failed      result = "error"       // any other answer, such as 5xx
	unreachable result = "unreachable" // not even connected, so it was certainly not accepted
	noAnswer    result = "no_answer"   // it may have been accepted
)

// message is one that this worker has claimed.
type message struct {
	ID, CampaignID int64
	Key            string
	Address        string
	Subject        *string // nil for an SMS
	Body           string
	Attempt        int // the number of the request that comes now
	Consent        bool
}

// queue is the part of the database that all workers share. The time always comes from the database, because the
// clocks of computers differ.
type queue struct {
	db        *pgxpool.Pool
	worker    string
	claimTime time.Duration
}

// take claims the next message and reserves the moment to send it. That is a repeat if one is due, or else the message
// that has been due for the longest time. Otherwise repeats would wait until a big campaign has sent everything else.
//
// Without a message, it returns how long to wait before asking again. That is 0 if there may be another message right
// now, and less than 0 if nothing is due.
//
// Locking the channel lets only one worker at a time choose, which keeps the shared limit. The claim ends by itself,
// so if this worker crashes, another one takes over.
func (q queue) take(ctx context.Context, channel string) (*message, time.Duration, error) {
	var claimed *message
	var wait time.Duration
	err := q.change(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT FROM channels WHERE name = $1 FOR UPDATE", channel); err != nil {
			return fmt.Errorf("lock channel: %w", err)
		}
		var seconds float64
		if err := tx.QueryRow(ctx, `
			SELECT greatest(0, extract(epoch FROM greatest(next_request_at, paused_until) - clock_timestamp()))::float8
			FROM channels WHERE name = $1`, channel).Scan(&seconds); err != nil {
			return fmt.Errorf("read channel: %w", err)
		}
		if seconds > 0 {
			wait = time.Duration(seconds * float64(time.Second))
			return nil
		}

		rows, err := tx.Query(ctx, `
			SELECT m.id, m.campaign_id, m.key::text, m.address, m.subject, m.body, m.attempts + 1,
			       CASE m.channel WHEN 'sms' THEN u.sms_consent ELSE u.email_consent END
			FROM messages m JOIN users u ON u.id = m.user_id
			WHERE m.channel = $1 AND m.status = 'waiting' AND m.next_attempt_at <= statement_timestamp()
			ORDER BY m.attempts = 0, m.next_attempt_at LIMIT 1
			FOR UPDATE OF m SKIP LOCKED`, channel)
		if err != nil {
			return fmt.Errorf("find message: %w", err)
		}
		m, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[message])
		if errors.Is(err, pgx.ErrNoRows) {
			wait = -1
			return nil
		}
		if err != nil {
			return fmt.Errorf("find message: %w", err)
		}
		// If the last request has no result, its worker crashed or couldn't save it.
		if _, err := tx.Exec(ctx, `
			UPDATE attempts SET result = 'no_answer', finished_at = clock_timestamp()
			WHERE message_id = $1 AND result IS NULL`, m.ID); err != nil {
			return fmt.Errorf("close last attempt: %w", err)
		}
		switch {
		case m.Attempt > maxAttempts:
			return giveUp(ctx, tx, m.ID, "failed")
		case !m.Consent:
			return giveUp(ctx, tx, m.ID, "skipped")
		}

		// The next message may follow after the usual distance. Time that nobody used is not made up for.
		if _, err := tx.Exec(ctx, `
			UPDATE channels SET next_request_at = greatest(next_request_at, clock_timestamp() - $2::interval) + $2::interval
			WHERE name = $1`, channel, time.Second/perSecond); err != nil {
			return fmt.Errorf("reserve time: %w", err)
		}
		if _, err := tx.Exec(ctx, "UPDATE messages SET attempts = $2, next_attempt_at = clock_timestamp() + $3::interval WHERE id = $1",
			m.ID, m.Attempt, q.claimTime); err != nil {
			return fmt.Errorf("claim message: %w", err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO attempts (message_id, number, worker, started_at) VALUES ($1, $2, $3, clock_timestamp())",
			m.ID, m.Attempt, q.worker); err != nil {
			return fmt.Errorf("save attempt: %w", err)
		}
		claimed = &m
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return claimed, wait, nil
}

// giveUp ends a message that wasn't sent. If a request may have been accepted, the status is "unknown" instead.
func giveUp(ctx context.Context, tx pgx.Tx, id int64, status string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE messages
		SET status = CASE WHEN EXISTS (SELECT FROM attempts WHERE message_id = $1 AND result = 'no_answer') THEN 'unknown' ELSE $2 END
		WHERE id = $1`, id, status); err != nil {
		return fmt.Errorf("give up: %w", err)
	}
	return nil
}

// finish saves the result of a request. If the message isn't done, it is due again after the wait. After HTTP 429,
// nothing is sent on the channel during the pause.
//
// Waits count from now(), the start of the transaction, because that is right after the answer.
//
// The result can be late, after another worker has taken over. Then it only counts if the message was accepted.
func (q queue) finish(ctx context.Context, channel string, m message, answer answer, wait, pause time.Duration) error {
	return q.change(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if answer.result == throttled {
			if _, err := tx.Exec(ctx, "UPDATE channels SET paused_until = greatest(paused_until, now() + $2::interval) WHERE name = $1",
				channel, pause); err != nil {
				return fmt.Errorf("pause channel: %w", err)
			}
		}
		var current bool
		if err := tx.QueryRow(ctx, "SELECT status = 'waiting' AND attempts = $2 FROM messages WHERE id = $1 FOR UPDATE", m.ID, m.Attempt).
			Scan(&current); err != nil {
			return fmt.Errorf("lock message: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE attempts SET result = $3, status_code = nullif($4, 0), finished_at = now()
			WHERE message_id = $1 AND number = $2`, m.ID, m.Attempt, string(answer.result), answer.statusCode); err != nil {
			return fmt.Errorf("save result: %w", err)
		}
		switch {
		case answer.result == accepted:
			if _, err := tx.Exec(ctx, "UPDATE messages SET status = 'sent' WHERE id = $1", m.ID); err != nil {
				return fmt.Errorf("save sent message: %w", err)
			}
		case !current:
		case answer.result == rejected || m.Attempt >= maxAttempts:
			return giveUp(ctx, tx, m.ID, "failed")
		default:
			if _, err := tx.Exec(ctx, "UPDATE messages SET next_attempt_at = now() + $2::interval WHERE id = $1", m.ID, wait); err != nil {
				return fmt.Errorf("save wait: %w", err)
			}
		}
		return nil
	})
}

// change runs a transaction. It doesn't stop halfway when the worker is stopped.
func (q queue) change(ctx context.Context, do func(context.Context, pgx.Tx) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), queueTimeout)
	defer cancel()
	return pgx.BeginFunc(ctx, q.db, func(tx pgx.Tx) error { return do(ctx, tx) })
}
