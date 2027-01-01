//go:build integration

package campaign_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/campaign"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

const (
	brief     = "Remind people in Istanbul who left something in their cart"
	audience  = `{"answer":"rule","rule":{"conditions":[{"field":"city","operator":"in","cities":["Istanbul"]},{"field":"last_cart_add","operator":"within_days","days":30}]}}`
	nobody    = `{"answer":"rule","rule":{"conditions":[{"field":"city","operator":"in","cities":["Istanbul"]},{"field":"last_purchase","operator":"within_days","days":30}]}}`
	consentTo = "UPDATE users SET sms_consent = $2 WHERE id = $1"
)

var (
	draft   = content.Draft{SMS: "Hi {{first_name}}", Subject: "News for {{city}}", Body: "Hello {{first_name}},\nbye"}
	edited  = content.Draft{SMS: "Hello {{first_name}}", Subject: "News", Body: "Bye"}
	tooLong = content.Draft{SMS: strings.Repeat("a", 161), Subject: "News", Body: "Bye"}
)

// newShop creates a database with these people in Istanbul, who all have a cart: Ada can be reached on both
// channels, Can by SMS, and Ece by email. Nil agreed to nothing, and Ali has no phone and no email. Su lives in
// Ankara.
func newShop(t *testing.T) *pgxpool.Pool {
	t.Helper()
	conn := testdb.ConnectWithTables(t)
	if _, err := conn.Exec(t.Context(), `
		INSERT INTO users (id, first_name, last_name, city, signup_date, sms_consent, phone, email_consent, email) VALUES
			(1, 'Ada', 'A', 'Istanbul', '2025-01-01', true, '+900000000001', true, 'ada@example.com'),
			(2, 'Can', 'B', 'Istanbul', '2025-01-01', true, '+900000000002', false, 'can@example.com'),
			(3, 'Ece', 'C', 'Istanbul', '2025-01-01', false, '+900000000003', true, 'ece@example.com'),
			(4, 'Nil', 'D', 'Istanbul', '2025-01-01', false, '+900000000004', false, 'nil@example.com'),
			(5, 'Ali', 'E', 'Istanbul', '2025-01-01', true, NULL, true, NULL),
			(6, 'Su', 'F', 'Ankara', '2025-01-01', true, '+900000000006', true, 'su@example.com');
		INSERT INTO shopping_events (user_id, kind, occurred_at, amount)
		SELECT id, 'cart_add', now() - interval '1 day', 100 FROM users`); err != nil {
		t.Fatalf("add people: %v", err)
	}
	db, err := pgxpool.New(t.Context(), conn.Config().ConnString())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

func save(t *testing.T, db *pgxpool.Pool, d content.Draft) campaign.Campaign {
	t.Helper()
	c, _, err := campaign.Save(t.Context(), db, brief, []byte(audience), d, time.Now())
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	return c
}

func exec(t *testing.T, db *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// state is what the database knows about a campaign.
type state struct {
	draft             content.Draft
	version           int32
	approved, started bool
	messages          int
}

func load(t *testing.T, db *pgxpool.Pool, id int64) state {
	t.Helper()
	var s state
	if err := db.QueryRow(t.Context(), `
		SELECT sms, subject, body, version, approved_at IS NOT NULL, started_at IS NOT NULL,
		       (SELECT count(*) FROM messages WHERE campaign_id = c.id)
		FROM campaigns c WHERE id = $1`, id).
		Scan(&s.draft.SMS, &s.draft.Subject, &s.draft.Body, &s.version, &s.approved, &s.started, &s.messages); err != nil {
		t.Fatalf("load campaign %d: %v", id, err)
	}
	return s
}

func count(t *testing.T, db *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(t.Context(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestSave(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	for name, tt := range map[string]struct {
		draft content.Draft
		ready bool
	}{"ready": {draft, true}, "not ready": {tooLong, false}} {
		t.Run(name, func(t *testing.T) {
			c, check, err := campaign.Save(t.Context(), db, brief, []byte(audience), tt.draft, time.Now())
			if err != nil {
				t.Fatalf("Save: %v", err)
			}
			if c.Version != 1 || c.BySMS != 2 || c.ByEmail != 2 {
				t.Errorf("campaign = %+v, want version 1 with 2 SMS and 2 emails", c)
			}
			if ready := len(check.Problems) == 0; ready != tt.ready {
				t.Errorf("problems = %+v, want ready = %t", check.Problems, tt.ready)
			}
			if got, want := load(t, db, c.ID), (state{draft: tt.draft, version: 1}); got != want {
				t.Errorf("saved %+v, want %+v", got, want)
			}
		})
	}
}

func TestSaveNothing(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	for name, tt := range map[string]struct {
		audience string
		want     error
	}{
		"nobody can be reached":        {nobody, content.ErrNobodyReachable},
		"audience that isn't valid":    {`{"answer":"no_audience"}`, content.ErrInvalidAudience},
		"audience that ignores a city": {`{"answer":"everyone"}`, content.ErrInvalidAudience},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := campaign.Save(t.Context(), db, brief, []byte(tt.audience), draft, time.Now()); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if n := count(t, db, "campaigns"); n != 0 {
				t.Errorf("%d campaigns are saved, want none", n)
			}
		})
	}
}

func TestEdit(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	c := save(t, db, draft)
	got, check, err := campaign.Edit(t.Context(), db, c.ID, 2, edited)
	if want := (campaign.Campaign{ID: c.ID, Version: 2, BySMS: 2, ByEmail: 2}); err != nil || got != want {
		t.Errorf("Edit = %+v, %v, want %+v", got, err, want)
	}
	if len(check.Problems) > 0 || check.Preview.SMS != "Hello Ada" && check.Preview.SMS != "Hello Can" {
		t.Errorf("check = %+v, want a ready draft with a real name", check)
	}
	if got, want := load(t, db, c.ID), (state{draft: edited, version: 2}); got != want {
		t.Errorf("saved %+v, want %+v", got, want)
	}

	// A draft that isn't ready is saved too, and a version can be left out.
	if _, check, err := campaign.Edit(t.Context(), db, c.ID, 5, tooLong); err != nil || len(check.Problems) == 0 {
		t.Errorf("Edit = %+v, %v, want a problem", check, err)
	}
	want := state{draft: tooLong, version: 5}
	if got := load(t, db, c.ID); got != want {
		t.Errorf("saved %+v, want %+v", got, want)
	}

	// Edits can arrive in the wrong order.
	for _, version := range []int32{5, 4, 1, 0, -1} {
		if _, _, err := campaign.Edit(t.Context(), db, c.ID, version, draft); !errors.Is(err, campaign.ErrOldVersion) {
			t.Errorf("version %d: error = %v, want %v", version, err, campaign.ErrOldVersion)
		}
	}
	if got := load(t, db, c.ID); got != want {
		t.Errorf("after older edits: saved %+v, want %+v", got, want)
	}
	if _, _, err := campaign.Edit(t.Context(), db, c.ID+1, 2, draft); !errors.Is(err, campaign.ErrUnknown) {
		t.Errorf("error = %v, want %v", err, campaign.ErrUnknown)
	}
}

// The numbers and the limits are for the people who can be reached now.
func TestEditAfterConsentChanged(t *testing.T) {
	t.Parallel()

	db := newShop(t)
	c := save(t, db, draft)
	exec(t, db, consentTo, 2, false)
	if got, _, err := campaign.Edit(t.Context(), db, c.ID, 2, edited); err != nil || got.BySMS != 1 || got.ByEmail != 2 {
		t.Errorf("Edit = %+v, %v, want 1 SMS and 2 emails", got, err)
	}
	exec(t, db, "UPDATE users SET sms_consent = false, email_consent = false")
	if _, _, err := campaign.Edit(t.Context(), db, c.ID, 3, draft); !errors.Is(err, content.ErrNobodyReachable) {
		t.Errorf("error = %v, want %v", err, content.ErrNobodyReachable)
	}
	// The texts on the page have changed anyway.
	if got, want := load(t, db, c.ID), (state{draft: draft, version: 3}); got != want {
		t.Errorf("saved %+v, want %+v", got, want)
	}
}
