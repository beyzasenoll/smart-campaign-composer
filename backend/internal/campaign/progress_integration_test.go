//go:build integration

package campaign_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/campaign"
)

func latest(t *testing.T, db *pgxpool.Pool) []campaign.Progress {
	t.Helper()
	got, err := campaign.Latest(t.Context(), db)
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	return got
}

// send changes the messages like a worker does: Ada's SMS needed three requests, and Can's is still on its way. Ada's
// email was sent, and Ece's has failed.
func send(t *testing.T, db *pgxpool.Pool, c campaign.Campaign) {
	t.Helper()
	for _, a := range []struct {
		user               int
		channel            string
		number             int
		secondsAgo, millis int
		result             string // empty while it is running
		code               any
	}{
		{1, "sms", 1, 60, 100, "error", 500},
		{1, "sms", 2, 50, 200, "throttled", 429},
		{1, "sms", 3, 2, 300, "accepted", 200},
		{2, "sms", 1, 30, 5000, "no_answer", nil}, // must not count for the average time
		{2, "sms", 2, 1, 0, "", nil},
		{1, "email", 1, 60, 50, "accepted", 200},
		{3, "email", 1, 60, 150, "rejected", 422},
	} {
		exec(t, db, `
			INSERT INTO attempts (message_id, number, worker, started_at, finished_at, result, status_code)
			SELECT id, $4, 'w', now() - make_interval(secs => $5),
			       CASE WHEN $7 <> '' THEN now() - make_interval(secs => $5) + make_interval(secs => $6 / 1000.0) END, nullif($7, ''), $8
			FROM messages WHERE campaign_id = $1 AND user_id = $2 AND channel = $3`,
			c.ID, a.user, a.channel, a.number, a.secondsAgo, a.millis, a.result, a.code)
	}
	exec(t, db, "UPDATE messages SET status = CASE user_id WHEN 1 THEN 'sent' ELSE 'failed' END WHERE campaign_id = $1 AND user_id <> 2", c.ID)
}

func TestLatest(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	if got := latest(t, db); len(got) != 0 {
		t.Errorf("campaigns = %+v, want none", got)
	}
	save(t, db, draft) // not approved
	ready, started := approved(t, db), approved(t, db)
	start(t, db, started)
	send(t, db, started)
	exec(t, db, "UPDATE channels SET paused_until = now() + interval '1 hour' WHERE name = 'email'")
	exec(t, db, "UPDATE channels SET paused_until = now() - interval '1 hour' WHERE name = 'sms'")

	got := latest(t, db)
	for _, c := range got {
		for i, channel := range c.Channels {
			want := 0.0
			if channel.Channel == "email" {
				want = 3600
			}
			if channel.PausedSeconds > want || channel.PausedSeconds < want-60 {
				t.Errorf("%s is paused for %vs, want %vs", channel.Channel, channel.PausedSeconds, want)
			}
			c.Channels[i].PausedSeconds = 0 // changes all the time
		}
	}
	want := []campaign.Progress{
		{ID: started.ID, Version: 1, Brief: brief, Started: true, Channels: []campaign.ChannelProgress{
			{Channel: "sms", Waiting: 1, Sent: 1, RequestsPerSecond: 0.4, Repeats: 3, Throttled: 1, AverageMS: 200},
			{Channel: "email", Sent: 1, Failed: 1, AverageMS: 100},
		}},
		{ID: ready.ID, Version: 1, Brief: brief, Channels: []campaign.ChannelProgress{
			{Channel: "sms", Waiting: 2}, {Channel: "email", Waiting: 2},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("campaigns =\n%+v, want\n%+v", got, want)
	}

	exec(t, db, "UPDATE messages SET status = CASE user_id WHEN 1 THEN 'skipped' ELSE 'unknown' END WHERE campaign_id = $1 AND channel = 'sms'", started.ID)
	if sms := latest(t, db)[0].Channels[0]; sms.Skipped != 1 || sms.Unknown != 1 || sms.Waiting+sms.Sent != 0 {
		t.Errorf("SMS = %+v, want 1 skipped and 1 unknown", sms)
	}
}

// A campaign for one channel must not show the other one. Old campaigns make way, but never one that still has to do
// something.
func TestLatestShowsWhatMatters(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	exec(t, db, "UPDATE users SET email_consent = false")
	ready, running := approved(t, db), approved(t, db)
	start(t, db, running)
	var newest campaign.Campaign
	for range 12 {
		newest = approved(t, db)
		start(t, db, newest)
		exec(t, db, "UPDATE messages SET status = 'sent' WHERE campaign_id = $1", newest.ID)
	}
	got := latest(t, db)
	if len(got) != 12 || got[0].ID != newest.ID || got[10].ID != running.ID || got[11].ID != ready.ID {
		t.Errorf("%d campaigns = %+v, want the 10 newest ones and the 2 that aren't finished", len(got), got)
	}
	if len(got) > 0 && (len(got[0].Channels) != 1 || got[0].Channels[0].Channel != "sms") {
		t.Errorf("channels = %+v, want only SMS", got[0].Channels)
	}
}

func TestReadTotals(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	approved(t, db) // not started, so its messages don't count yet
	for range 2 {
		c := approved(t, db)
		start(t, db, c)
		send(t, db, c)
	}
	got, err := campaign.ReadTotals(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	want := campaign.Totals{
		Messages: map[[2]string]int64{{"sms", "waiting"}: 2, {"sms", "sent"}: 2, {"email", "sent"}: 2, {"email", "failed"}: 2},
		Requests: map[[2]string]int64{
			{"sms", "error"}: 2, {"sms", "throttled"}: 2, {"sms", "accepted"}: 2, {"sms", "no_answer"}: 2,
			{"email", "accepted"}: 2, {"email", "rejected"}: 2,
		},
		Responses: map[string]campaign.Responses{"sms": {Count: 6, Time: 1200 * time.Millisecond}, "email": {Count: 4, Time: 400 * time.Millisecond}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("totals =\n%+v, want\n%+v", got, want)
	}
}
