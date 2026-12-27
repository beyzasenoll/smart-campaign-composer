//go:build integration

package main

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

func TestRunCreatesTables(t *testing.T) {
	t.Parallel()

	url := testdb.New(t)
	if err := run(t.Context(), env(url)); err != nil {
		t.Fatalf("run: %v", err)
	}

	want := []string{
		"shopping_events.id bigint required",
		"shopping_events.user_id bigint required",
		"shopping_events.kind text required",
		"shopping_events.occurred_at timestamp with time zone required",
		"shopping_events.amount numeric required",
		"users.id bigint required",
		"users.first_name text required",
		"users.last_name text required",
		"users.email text optional",
		"users.phone text optional",
		"users.city text required",
		"users.signup_date date required",
		"users.sms_consent boolean required",
		"users.email_consent boolean required",
	}
	if got := columns(t, testdb.Connect(t, url)); !slices.Equal(got, want) {
		t.Errorf("columns:\n got %q\nwant %q", got, want)
	}
}

func TestRunAgainChangesNothing(t *testing.T) {
	t.Parallel()

	url := testdb.New(t)
	if err := run(t.Context(), env(url)); err != nil {
		t.Fatalf("first run: %v", err)
	}
	conn := testdb.Connect(t, url)
	if _, err := conn.Exec(t.Context(), `
		INSERT INTO users (id, first_name, last_name, city, signup_date, sms_consent, email_consent)
		VALUES (1000000, 'Test', 'Person', 'Istanbul', '2026-01-01', true, false)`); err != nil {
		t.Fatalf("add a user: %v", err)
	}
	if _, err := conn.Exec(t.Context(), `
		INSERT INTO shopping_events (user_id, kind, occurred_at, amount)
		VALUES (1000000, 'cart_add', '2026-01-02 10:00:00+00', 129.90)`); err != nil {
		t.Fatalf("add a shopping event: %v", err)
	}
	const (
		userRows   = "SELECT u::text FROM users u ORDER BY id"
		eventRows  = "SELECT e::text FROM shopping_events e ORDER BY id"
		migrations = "SELECT m::text FROM goose_db_version m ORDER BY id"
	)
	columnsBefore := columns(t, conn)
	usersBefore := texts(t, conn, userRows)
	eventsBefore := texts(t, conn, eventRows)
	migrationsBefore := texts(t, conn, migrations)

	if err := run(t.Context(), env(url)); err != nil {
		t.Fatalf("second run: %v", err)
	}

	if got := columns(t, conn); !slices.Equal(got, columnsBefore) {
		t.Errorf("columns changed:\n got %q\nwant %q", got, columnsBefore)
	}
	if got := texts(t, conn, userRows); !slices.Equal(got, usersBefore) {
		t.Errorf("users changed:\n got %q\nwant %q", got, usersBefore)
	}
	if got := texts(t, conn, eventRows); !slices.Equal(got, eventsBefore) {
		t.Errorf("shopping events changed:\n got %q\nwant %q", got, eventsBefore)
	}
	if got := texts(t, conn, migrations); !slices.Equal(got, migrationsBefore) {
		t.Errorf("migration history changed:\n got %q\nwant %q", got, migrationsBefore)
	}
}

// columns describes every column of our own tables, in a fixed order.
func columns(t *testing.T, conn *pgx.Conn) []string {
	t.Helper()
	return texts(t, conn, `
		SELECT table_name || '.' || column_name || ' ' || data_type ||
		       CASE is_nullable WHEN 'YES' THEN ' optional' ELSE ' required' END
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name <> 'goose_db_version'
		ORDER BY table_name, ordinal_position`)
}

// texts returns the rows of a query with one text column.
func texts(t *testing.T, conn *pgx.Conn, query string) []string {
	t.Helper()
	rows, err := conn.Query(t.Context(), query)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("read rows: %v", err)
	}
	return got
}
