package campaign

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Progress is how far an approved campaign is.
type Progress struct {
	ID       int64             `json:"id"`
	Version  int32             `json:"version"`
	Brief    string            `json:"brief"`
	Started  bool              `json:"started"`
	Channels []ChannelProgress `json:"channels"` // only those with messages, SMS first
}

// ChannelProgress has the numbers of one channel of a campaign.
type ChannelProgress struct {
	Channel string `json:"channel"`

	// Each message counts once.
	Waiting int `json:"waiting"`
	Sent    int `json:"sent"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
	Unknown int `json:"unknown"`

	RequestsPerSecond float64 `json:"requestsPerSecond"` // in the last 5 seconds
	Repeats           int     `json:"repeats"`           // requests for a message after its first one
	Throttled         int     `json:"throttled"`         // requests with the answer 429
	AverageMS         float64 `json:"averageMs"`         // until an answer. 0 if there was none
	PausedSeconds     float64 `json:"pausedSeconds"`     // for all campaigns. 0 if the channel isn't paused
}

// Latest returns the newest approved and started campaigns, and every older one that isn't finished.
func Latest(ctx context.Context, db Database) ([]Progress, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	rows, err := db.Query(ctx, `
		WITH latest AS (
			SELECT id, version, brief, started_at IS NOT NULL AS started FROM campaigns c
			WHERE approved_at IS NOT NULL AND (
				id IN (SELECT id FROM campaigns WHERE approved_at IS NOT NULL ORDER BY id DESC LIMIT 10)
				OR id IN (SELECT campaign_id FROM messages WHERE status = 'waiting'))
		), numbers AS (
			SELECT m.campaign_id, m.channel,
			       count(*) FILTER (WHERE status = 'waiting') AS waiting,
			       count(*) FILTER (WHERE status = 'sent') AS sent,
			       count(*) FILTER (WHERE status = 'skipped') AS skipped,
			       count(*) FILTER (WHERE status = 'failed') AS failed,
			       count(*) FILTER (WHERE status = 'unknown') AS unknown
			FROM messages m JOIN latest ON latest.id = m.campaign_id GROUP BY 1, 2
		), requests AS (
			SELECT m.campaign_id, m.channel,
			       count(*) FILTER (WHERE a.started_at > now() - interval '5 seconds') / 5.0 AS per_second,
			       count(*) FILTER (WHERE a.number > 1) AS repeats,
			       count(*) FILTER (WHERE a.result = 'throttled') AS throttled,
			       1000 * avg(extract(epoch FROM a.finished_at - a.started_at)) FILTER (WHERE a.status_code IS NOT NULL) AS average
			FROM messages m JOIN latest ON latest.id = m.campaign_id JOIN attempts a ON a.message_id = m.id GROUP BY 1, 2
		)
		SELECT l.id, l.version, l.brief, l.started, n.channel, n.waiting, n.sent, n.skipped, n.failed, n.unknown,
		       coalesce(r.per_second, 0)::float8, coalesce(r.repeats, 0), coalesce(r.throttled, 0), coalesce(r.average, 0)::float8,
		       greatest(0, extract(epoch FROM c.paused_until - now()))::float8
		FROM latest l
		JOIN numbers n ON n.campaign_id = l.id
		JOIN channels c ON c.name = n.channel
		LEFT JOIN requests r ON r.campaign_id = l.id AND r.channel = n.channel
		ORDER BY l.id DESC, n.channel DESC`)
	if err != nil {
		return nil, fmt.Errorf("read progress: %w", err)
	}
	list := []Progress{} // not null in JSON
	var p Progress
	var c ChannelProgress
	_, err = pgx.ForEachRow(rows, []any{&p.ID, &p.Version, &p.Brief, &p.Started, &c.Channel, &c.Waiting, &c.Sent, &c.Skipped, &c.Failed,
		&c.Unknown, &c.RequestsPerSecond, &c.Repeats, &c.Throttled, &c.AverageMS, &c.PausedSeconds}, func() error {
		if len(list) == 0 || list[len(list)-1].ID != p.ID {
			list = append(list, p)
		}
		last := &list[len(list)-1]
		last.Channels = append(last.Channels, c)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read progress: %w", err)
	}
	return list, nil
}

// Totals are the numbers of all started campaigns together. What is 0 is missing.
type Totals struct {
	Messages  map[[2]string]int64 // by channel and status
	Requests  map[[2]string]int64 // by channel and result, without those that are still running
	Responses map[string]Responses
}

// Responses says how long the answers on one channel took together.
type Responses struct {
	Count int64
	Time  time.Duration
}

// ReadTotals counts all messages and requests.
func ReadTotals(ctx context.Context, db Database) (Totals, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	totals := Totals{map[[2]string]int64{}, map[[2]string]int64{}, map[string]Responses{}}
	var key [2]string
	var count, answers int64
	var took time.Duration
	rows, err := db.Query(ctx, "SELECT channel, status, count(*) FROM messages WHERE next_attempt_at IS NOT NULL GROUP BY 1, 2")
	if err != nil {
		return Totals{}, fmt.Errorf("count messages: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&key[0], &key[1], &count}, func() error {
		totals.Messages[key] = count
		return nil
	}); err != nil {
		return Totals{}, fmt.Errorf("count messages: %w", err)
	}

	rows, err = db.Query(ctx, `
		SELECT channel, result, count(*), count(status_code),
		       coalesce(sum(finished_at - started_at) FILTER (WHERE status_code IS NOT NULL), '0')
		FROM attempts JOIN messages ON id = message_id WHERE result IS NOT NULL GROUP BY 1, 2`)
	if err != nil {
		return Totals{}, fmt.Errorf("count requests: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&key[0], &key[1], &count, &answers, &took}, func() error {
		totals.Requests[key] = count
		sum := totals.Responses[key[0]]
		totals.Responses[key[0]] = Responses{sum.Count + answers, sum.Time + took}
		return nil
	}); err != nil {
		return Totals{}, fmt.Errorf("count requests: %w", err)
	}
	return totals, nil
}
