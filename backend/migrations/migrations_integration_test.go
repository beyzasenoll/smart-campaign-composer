//go:build integration

package migrations_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
	"github.com/beyzasenoll/smart-campaign-composer/backend/migrations"
)

// PostgreSQL error codes.
const (
	accepted     = ""
	missingValue = "23502"
	unknownUser  = "23503"
	failedCheck  = "23514"
	duplicate    = "23505"
)

func TestTableRules(t *testing.T) {
	t.Parallel()

	db, err := sql.Open("pgx", testdb.New(t))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Up(t.Context(), db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	const (
		addUser  = `INSERT INTO users (id, first_name, last_name, email, phone, city, signup_date, sms_consent, email_consent) VALUES `
		addEvent = `INSERT INTO shopping_events (user_id, kind, occurred_at, amount) VALUES `
	)
	if _, err := db.ExecContext(t.Context(), addUser+`(1, 'Test', 'Person', 'a@example.com', '1', 'Istanbul', '2026-01-01', true, true)`); err != nil {
		t.Fatalf("add a user: %v", err)
	}
	const (
		addCampaign = `INSERT INTO campaigns (brief, audience, audience_at, sms, subject, body, recipients, approved_at, started_at) VALUES ('a', '{}', now(), 'a', 'b', 'c', '', `
		addMessage  = `INSERT INTO messages (campaign_id, user_id, channel, address, subject, body) VALUES `
	)
	if _, err := db.ExecContext(t.Context(), addCampaign+`NULL, NULL)`); err != nil {
		t.Fatalf("add a campaign: %v", err)
	}

	tests := []struct {
		name string
		sql  string
		want string
	}{
		{"user without email and phone", addUser + `(2, 'Test', 'Person', NULL, NULL, 'Istanbul', '2026-01-01', true, true)`, accepted},
		{"user without city", addUser + `(3, 'Test', 'Person', NULL, NULL, NULL, '2026-01-01', true, true)`, missingValue},
		{"user without SMS consent value", addUser + `(4, 'Test', 'Person', NULL, NULL, 'Istanbul', '2026-01-01', NULL, true)`, missingValue},
		{"user without email consent value", addUser + `(5, 'Test', 'Person', NULL, NULL, 'Istanbul', '2026-01-01', true, NULL)`, missingValue},
		{"cart addition", addEvent + `(1, 'cart_add', now(), 129.90)`, accepted},
		{"purchase", addEvent + `(1, 'purchase', now(), 0)`, accepted},
		{"unknown kind", addEvent + `(1, 'refund', now(), 10)`, failedCheck},
		{"negative amount", addEvent + `(1, 'purchase', now(), -0.01)`, failedCheck},
		{"event for an unknown user", addEvent + `(999, 'purchase', now(), 10)`, unknownUser},
		{"approved and started campaign", addCampaign + `now(), now())`, accepted},
		{"campaign started without approval", addCampaign + `NULL, now())`, failedCheck},
		{"SMS", addMessage + `(1, 1, 'sms', '1', NULL, 'Hi')`, accepted},
		{"email to the same person", addMessage + `(1, 1, 'email', 'a@example.com', 'News', 'Hi')`, accepted},
		{"second SMS to the same person", addMessage + `(1, 1, 'sms', '2', NULL, 'Hello')`, duplicate},
		{"SMS with a subject", addMessage + `(1, 1, 'sms', '1', 'News', 'Hi')`, failedCheck},
		{"email without a subject", addMessage + `(1, 1, 'email', 'a@example.com', NULL, 'Hi')`, failedCheck},
		{"message on an unknown channel", addMessage + `(1, 1, 'fax', '1', NULL, 'Hi')`, failedCheck},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := db.ExecContext(t.Context(), tt.sql)

			var pgErr *pgconn.PgError
			if err != nil && !errors.As(err, &pgErr) {
				t.Fatalf("unexpected error: %v", err)
			}
			got := accepted
			if pgErr != nil {
				got = pgErr.Code
			}
			if got != tt.want {
				t.Errorf("error code = %q, want %q", got, tt.want)
			}
		})
	}
}
