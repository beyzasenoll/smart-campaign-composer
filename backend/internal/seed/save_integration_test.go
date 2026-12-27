//go:build integration

package seed_test

import (
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/seed"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
	"github.com/beyzasenoll/smart-campaign-composer/backend/migrations"
)

func TestFillSavesEverything(t *testing.T) {
	t.Parallel()

	conn := connectWithTables(t)
	created, err := seed.Fill(t.Context(), conn, today)
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if !created {
		t.Error("Fill reported that it saved nothing")
	}

	_, events := seed.Generate(today)
	var wantKurus int64
	for _, e := range events {
		wantKurus += e.Kurus
	}
	checkCounts(t, conn, 5000, len(events))
	var gotKurus int64
	if err := conn.QueryRow(t.Context(), "SELECT (sum(amount) * 100)::bigint FROM shopping_events").Scan(&gotKurus); err != nil {
		t.Fatalf("add up amounts: %v", err)
	}
	if gotKurus != wantKurus {
		t.Errorf("total amount = %d kuruş, want %d", gotKurus, wantKurus)
	}
}

func TestFillSameDayGivesSameRows(t *testing.T) {
	t.Parallel()

	first, second := connectWithTables(t), connectWithTables(t)
	if _, err := seed.Fill(t.Context(), first, today); err != nil {
		t.Fatalf("fill the first database: %v", err)
	}
	if _, err := seed.Fill(t.Context(), second, today.Add(18*time.Hour)); err != nil {
		t.Fatalf("fill the second database: %v", err)
	}

	for _, query := range []string{
		"SELECT u::text FROM users u ORDER BY u.id",
		"SELECT e::text FROM shopping_events e ORDER BY e.id",
	} {
		got, want := queryTexts(t, second, query), queryTexts(t, first, query)
		if len(want) == 0 || len(got) != len(want) {
			t.Errorf("%s: %d and %d rows, want the same number and at least one", query, len(want), len(got))
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: row %d differs:\nfirst  %s\nsecond %s", query, i, want[i], got[i])
				break
			}
		}
	}
}

func TestFillLeavesExistingUsersAlone(t *testing.T) {
	t.Parallel()

	conn := connectWithTables(t)
	// This ID is also in the generated data.
	if _, err := conn.Exec(t.Context(), `
		INSERT INTO users (id, first_name, last_name, city, signup_date, sms_consent, email_consent)
		VALUES (1, 'Existing', 'Person', 'Istanbul', '2026-01-01', true, false)`); err != nil {
		t.Fatalf("add a user: %v", err)
	}
	const userRows = "SELECT u::text FROM users u ORDER BY u.id"
	before := queryTexts(t, conn, userRows)

	created, err := seed.Fill(t.Context(), conn, today)
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if created {
		t.Error("Fill reported that it saved data")
	}
	checkCounts(t, conn, 1, 0)
	if after := queryTexts(t, conn, userRows); !slices.Equal(after, before) {
		t.Errorf("user changed:\n got %q\nwant %q", after, before)
	}
}

func TestFillSavesAllOrNothing(t *testing.T) {
	t.Parallel()

	conn := connectWithTables(t)
	if _, err := conn.Exec(t.Context(), "ALTER TABLE shopping_events ADD CONSTRAINT refuse_all CHECK (false)"); err != nil {
		t.Fatalf("make events fail: %v", err)
	}
	if _, err := seed.Fill(t.Context(), conn, today); err == nil {
		t.Error("Fill succeeded, want an error")
	}
	checkCounts(t, conn, 0, 0)

	if _, err := conn.Exec(t.Context(), "ALTER TABLE shopping_events DROP CONSTRAINT refuse_all"); err != nil {
		t.Fatalf("remove the cause: %v", err)
	}
	if _, err := seed.Fill(t.Context(), conn, today); err != nil {
		t.Fatalf("Fill after removing the cause: %v", err)
	}
	_, events := seed.Generate(today)
	checkCounts(t, conn, 5000, len(events))
}

// connectWithTables connects to a new database that has tables but no rows.
func connectWithTables(t *testing.T) *pgx.Conn {
	t.Helper()

	url := testdb.New(t)
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	if err := migrations.Up(t.Context(), db); err != nil {
		t.Fatalf("create tables: %v", err)
	}
	return testdb.Connect(t, url)
}

func checkCounts(t *testing.T, conn *pgx.Conn, wantUsers, wantEvents int) {
	t.Helper()

	var users, events int
	if err := conn.QueryRow(t.Context(),
		"SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM shopping_events)").Scan(&users, &events); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if users != wantUsers || events != wantEvents {
		t.Errorf("%d users and %d events, want %d and %d", users, events, wantUsers, wantEvents)
	}
}

// queryTexts returns the rows of a query with one text column.
func queryTexts(t *testing.T, conn *pgx.Conn, query string) []string {
	t.Helper()

	rows, err := conn.Query(t.Context(), query)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	texts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("read rows: %v", err)
	}
	return texts
}
