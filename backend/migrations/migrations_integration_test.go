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
