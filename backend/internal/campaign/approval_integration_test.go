//go:build integration

package campaign_test

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/campaign"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
)

func approve(t *testing.T, db *pgxpool.Pool, c campaign.Campaign) {
	t.Helper()
	if _, _, err := campaign.Approve(t.Context(), db, c.ID, c.Version, brief); err != nil {
		t.Fatalf("Approve: %v", err)
	}
}

func approved(t *testing.T, db *pgxpool.Pool) campaign.Campaign {
	t.Helper()
	c := save(t, db, draft)
	approve(t, db, c)
	return c
}

func start(t *testing.T, db *pgxpool.Pool, c campaign.Campaign) {
	t.Helper()
	if err := campaign.Start(t.Context(), db, c.ID, c.Version); err != nil {
		t.Fatalf("Start: %v", err)
	}
}

func TestApproveSavesMessages(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	save(t, db, edited) // another campaign, which must stay as it is
	c := save(t, db, draft)
	approve(t, db, c)
	if got, want := load(t, db, c.ID), (state{draft: draft, version: 1, approved: true, messages: 4}); got != want {
		t.Errorf("campaign = %+v, want %+v", got, want)
	}

	type message struct {
		User                            int64
		Channel, Address, Subject, Body string
	}
	rows, err := db.Query(t.Context(), `
		SELECT user_id, channel, address, coalesce(subject, '-'), body FROM messages WHERE campaign_id = $1 ORDER BY user_id, channel`, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := pgx.CollectRows(rows, pgx.RowToStructByPos[message])
	if err != nil {
		t.Fatal(err)
	}
	want := []message{
		{1, "email", "ada@example.com", "News for Istanbul", "Hello Ada,\nbye"},
		{1, "sms", "+900000000001", "-", "Hi Ada"},
		{2, "sms", "+900000000002", "-", "Hi Can"},
		{3, "email", "ece@example.com", "News for Istanbul", "Hello Ece,\nbye"},
	}
	if !slices.Equal(messages, want) {
		t.Errorf("messages = %+v, want %+v", messages, want)
	}
	if n := count(t, db, "messages"); n != 4 {
		t.Errorf("%d messages in all campaigns, want 4", n)
	}
}

func TestApproveRefused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		draft   content.Draft
		change  string // what happens to the people after the campaign was saved
		version int32
		brief   string
		other   bool // another campaign that doesn't exist
		want    error
	}{
		{name: "not ready", draft: tooLong, version: 1, brief: brief, want: campaign.ErrNotReady},
		{name: "older version", draft: draft, version: 0, brief: brief, want: campaign.ErrOldVersion},
		{name: "newer version", draft: draft, version: 2, brief: brief, want: campaign.ErrOldVersion},
		{name: "another brief", draft: draft, version: 1, brief: brief + ".", want: campaign.ErrOtherBrief},
		{name: "unknown campaign", draft: draft, version: 1, brief: brief, other: true, want: campaign.ErrUnknown},
		{name: "nobody can be reached", draft: draft, version: 1, brief: brief, want: content.ErrNobodyReachable,
			change: "UPDATE users SET sms_consent = false, email_consent = false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := newShop(t)
			c := save(t, db, tt.draft)
			if tt.change != "" {
				exec(t, db, tt.change)
			}
			id := c.ID
			if tt.other {
				id++
			}
			if _, _, err := campaign.Approve(t.Context(), db, id, tt.version, tt.brief); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if got, want := load(t, db, c.ID), (state{draft: tt.draft, version: 1}); got != want {
				t.Errorf("campaign = %+v, want %+v", got, want)
			}
		})
	}
}

// Otherwise the marketer would approve numbers, or people, that they have never seen.
func TestApproveRefusesChangedRecipients(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		change         string
		bySMS, byEmail int
	}{
		"someone withdraws consent":   {"UPDATE users SET sms_consent = false WHERE id = 2", 1, 2},
		"someone gives consent":       {"UPDATE users SET sms_consent = true WHERE id = 4", 3, 2},
		"one person replaces another": {"UPDATE users SET sms_consent = NOT sms_consent WHERE id IN (2, 4)", 2, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := newShop(t)
			c := save(t, db, draft)
			exec(t, db, tt.change)
			got, check, err := campaign.Approve(t.Context(), db, c.ID, 1, brief)
			if !errors.Is(err, campaign.ErrRecipientsChanged) {
				t.Fatalf("error = %v, want %v", err, campaign.ErrRecipientsChanged)
			}
			if want := (campaign.Campaign{ID: c.ID, Version: 2, BySMS: tt.bySMS, ByEmail: tt.byEmail}); got != want || check.Preview.SMS == "" {
				t.Errorf("Approve = %+v with %+v, want %+v and a new check", got, check, want)
			}
			if got, want := load(t, db, c.ID), (state{draft: draft, version: 2}); got != want {
				t.Errorf("campaign = %+v, want %+v", got, want)
			}

			// A second click that was already on its way is still for the old numbers.
			if _, _, err := campaign.Approve(t.Context(), db, c.ID, 1, brief); !errors.Is(err, campaign.ErrOldVersion) {
				t.Errorf("second click: error = %v, want %v", err, campaign.ErrOldVersion)
			}
			approve(t, db, got)
			if got := load(t, db, c.ID); !got.approved || got.messages != tt.bySMS+tt.byEmail {
				t.Errorf("campaign = %+v, want it approved with %d messages", got, tt.bySMS+tt.byEmail)
			}
		})
	}
}

// 40 days later, nobody has left a cart "in the last 30 days". But the marketer has seen the list from today.
func TestTimeDoesNotChangeTheRecipients(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	c := save(t, db, draft)
	exec(t, db, "UPDATE campaigns SET audience_at = audience_at - interval '40 days'")
	exec(t, db, "UPDATE shopping_events SET occurred_at = occurred_at - interval '40 days'")
	approve(t, db, c)
	if got := load(t, db, c.ID); got.messages != 4 {
		t.Errorf("%d messages, want 4", got.messages)
	}
}

func TestApproveSavesAllOrNothing(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	c := save(t, db, draft)
	exec(t, db, "ALTER TABLE messages ADD CONSTRAINT broken CHECK (user_id <> 3)")
	if _, _, err := campaign.Approve(t.Context(), db, c.ID, 1, brief); err == nil {
		t.Error("Approve succeeded, want the error of the database")
	}
	if got, want := load(t, db, c.ID), (state{draft: draft, version: 1}); got != want {
		t.Errorf("campaign = %+v, want %+v", got, want)
	}
	exec(t, db, "ALTER TABLE messages DROP CONSTRAINT broken")
	approve(t, db, c)
	if got := load(t, db, c.ID); got.messages != 4 {
		t.Errorf("%d messages, want 4", got.messages)
	}
}

func TestChangeCancelsApproval(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		change func(*testing.T, *pgxpool.Pool, campaign.Campaign) error
		want   state
	}{
		"an edit": {func(t *testing.T, db *pgxpool.Pool, c campaign.Campaign) error {
			_, _, err := campaign.Edit(t.Context(), db, c.ID, 2, edited)
			return err
		}, state{draft: edited, version: 2}},
		"an edit back to the same texts": {func(t *testing.T, db *pgxpool.Pool, c campaign.Campaign) error {
			_, _, err := campaign.Edit(t.Context(), db, c.ID, 2, draft)
			return err
		}, state{draft: draft, version: 2}},
		"canceling": {func(t *testing.T, db *pgxpool.Pool, c campaign.Campaign) error {
			return campaign.Cancel(t.Context(), db, c.ID)
		}, state{draft: draft, version: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := newShop(t)
			other, c := approved(t, db), approved(t, db)
			if err := tt.change(t, db, c); err != nil {
				t.Fatal(err)
			}
			if got := load(t, db, c.ID); got != tt.want {
				t.Errorf("campaign = %+v, want %+v", got, tt.want)
			}
			if err := campaign.Start(t.Context(), db, c.ID, tt.want.version); !errors.Is(err, campaign.ErrNotApproved) {
				t.Errorf("Start: error = %v, want %v", err, campaign.ErrNotApproved)
			}
			if got := load(t, db, other.ID); !got.approved || got.messages != 4 {
				t.Errorf("another campaign = %+v, want it still approved", got)
			}
			c.Version = tt.want.version
			approve(t, db, c)
			start(t, db, c)
		})
	}

	t.Run("nothing to cancel", func(t *testing.T) {
		t.Parallel()
		db := newShop(t)
		c := save(t, db, draft)
		if err := campaign.Cancel(t.Context(), db, c.ID); err != nil {
			t.Errorf("error = %v, want none, because the click may be a repeat", err)
		}
		if err := campaign.Cancel(t.Context(), db, c.ID+1); !errors.Is(err, campaign.ErrUnknown) {
			t.Errorf("error = %v, want %v", err, campaign.ErrUnknown)
		}
	})
}

func TestStart(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	c := save(t, db, draft)
	if err := campaign.Start(t.Context(), db, c.ID, 1); !errors.Is(err, campaign.ErrNotApproved) {
		t.Errorf("without approval: error = %v, want %v", err, campaign.ErrNotApproved)
	}
	approve(t, db, c)
	for id, tt := range map[int64]struct {
		version int32
		want    error
	}{c.ID: {2, campaign.ErrOldVersion}, c.ID + 1: {1, campaign.ErrUnknown}} {
		if err := campaign.Start(t.Context(), db, id, tt.version); !errors.Is(err, tt.want) {
			t.Errorf("error = %v, want %v", err, tt.want)
		}
	}
	want := state{draft: draft, version: 1, approved: true, messages: 4}
	if got := load(t, db, c.ID); got != want {
		t.Errorf("campaign = %+v, want %+v", got, want)
	}
	start(t, db, c)
	want.started = true
	if got := load(t, db, c.ID); got != want {
		t.Errorf("campaign = %+v, want %+v", got, want)
	}

	// From now on, nothing can change it.
	if _, _, err := campaign.Edit(t.Context(), db, c.ID, 2, edited); !errors.Is(err, campaign.ErrStarted) {
		t.Errorf("Edit: error = %v, want %v", err, campaign.ErrStarted)
	}
	if err := campaign.Cancel(t.Context(), db, c.ID); !errors.Is(err, campaign.ErrStarted) {
		t.Errorf("Cancel: error = %v, want %v", err, campaign.ErrStarted)
	}
	exec(t, db, consentTo, 4, true)
	approve(t, db, c) // a repeat, which must not add Nil
	start(t, db, c)
	if got := load(t, db, c.ID); got != want {
		t.Errorf("campaign = %+v, want %+v", got, want)
	}
}

func TestManyClicksAtOnce(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	c := save(t, db, draft)
	for _, err := range atOnce(10, func() error {
		_, _, err := campaign.Approve(t.Context(), db, c.ID, 1, brief)
		return err
	}) {
		if err != nil {
			t.Errorf("approve: %v", err)
		}
	}
	want := state{draft: draft, version: 1, approved: true, messages: 4}
	if got := load(t, db, c.ID); got != want {
		t.Errorf("campaign = %+v, want %+v", got, want)
	}
	for _, err := range atOnce(10, func() error { return campaign.Start(t.Context(), db, c.ID, 1) }) {
		if err != nil {
			t.Errorf("start: %v", err)
		}
	}
	want.started = true
	if got := load(t, db, c.ID); got != want {
		t.Errorf("campaign = %+v, want %+v", got, want)
	}
}

// Workers take messages that are due, and a message of a campaign that wasn't started is never due.
func TestStartReleasesOnlyItsMessages(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	other, c := approved(t, db), approved(t, db)
	due := func(c campaign.Campaign) (n int) {
		t.Helper()
		if err := db.QueryRow(t.Context(), "SELECT count(*) FROM messages WHERE campaign_id = $1 AND next_attempt_at <= now()", c.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := due(c); n != 0 {
		t.Errorf("%d messages are due before the start, want 0", n)
	}
	start(t, db, c)
	if n := due(c); n != 4 {
		t.Errorf("%d messages are due after the start, want 4", n)
	}
	if n := due(other); n != 0 {
		t.Errorf("%d messages of another campaign are due, want 0", n)
	}

	exec(t, db, "UPDATE messages SET next_attempt_at = 'infinity' WHERE campaign_id = $1", c.ID)
	start(t, db, c) // a second click
	if n := due(c); n != 0 {
		t.Errorf("starting again made %d messages due, want 0", n)
	}
}

// Whichever comes first wins. A campaign must never be started with other texts than the approved ones.
func TestStartAndEditAtOnce(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	for range 30 {
		c := approved(t, db)
		var wg sync.WaitGroup
		var startErr, editErr error
		wg.Go(func() { startErr = campaign.Start(t.Context(), db, c.ID, 1) })
		wg.Go(func() { _, _, editErr = campaign.Edit(t.Context(), db, c.ID, 2, edited) })
		wg.Wait()

		got := load(t, db, c.ID)
		switch {
		case startErr == nil && errors.Is(editErr, campaign.ErrStarted):
			if want := (state{draft: draft, version: 1, approved: true, started: true, messages: 4}); got != want {
				t.Fatalf("started first: campaign = %+v, want %+v", got, want)
			}
		case editErr == nil && (errors.Is(startErr, campaign.ErrNotApproved) || errors.Is(startErr, campaign.ErrOldVersion)):
			if want := (state{draft: edited, version: 2}); got != want {
				t.Fatalf("edited first: campaign = %+v, want %+v", got, want)
			}
		default:
			t.Fatalf("Start: %v, Edit: %v, want exactly one to succeed", startErr, editErr)
		}
	}
}

// atOnce runs the function several times at the same moment, and returns all errors.
func atOnce(times int, do func() error) []error {
	errs := make([]error, times)
	begin := make(chan struct{})
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			<-begin
			errs[i] = do()
		})
	}
	time.Sleep(10 * time.Millisecond) // until all of them wait
	close(begin)
	wg.Wait()
	return errs
}
