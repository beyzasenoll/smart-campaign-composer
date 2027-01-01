//go:build integration

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

const (
	firstMigration = "00001_users_and_shopping_events.sql"
	duplicateTable = "42P07" // PostgreSQL error code
)

// TestMain lets a test start this test program again as the real setup program, because an exit code
// can only be seen from another process.
func TestMain(m *testing.M) {
	if os.Getenv("RUN_AS_SETUP") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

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
	// The tables for campaigns are tested where they are used.
	got := slices.DeleteFunc(columns(t, testdb.Connect(t, url)), func(column string) bool {
		return !strings.HasPrefix(column, "users.") && !strings.HasPrefix(column, "shopping_events.")
	})
	if !slices.Equal(got, want) {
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
	if got := texts(t, conn, "SELECT count(*)::text FROM users"); !slices.Equal(got, []string{"5000"}) {
		t.Errorf("users after the first run = %s, want 5000", got)
	}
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
	checkSameRows(t, "users", texts(t, conn, userRows), usersBefore)
	checkSameRows(t, "shopping events", texts(t, conn, eventRows), eventsBefore)
	if got := texts(t, conn, migrations); !slices.Equal(got, migrationsBefore) {
		t.Errorf("migration history changed:\n got %q\nwant %q", got, migrationsBefore)
	}
}

func TestRunAtTheSameTime(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		prepare func(t *testing.T, databaseURL string)
	}{
		{"empty database", func(*testing.T, string) {}},
		{"tables without users", func(t *testing.T, databaseURL string) {
			config, err := pgx.ParseConfig(databaseURL)
			if err != nil {
				t.Fatalf("parse database URL: %v", err)
			}
			if err := createTables(t.Context(), config); err != nil {
				t.Fatalf("create tables: %v", err)
			}
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			url := testdb.New(t)
			tt.prepare(t, url)

			// A setup that never gets the lock must fail the test, not block it.
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			errs := make(chan error)
			const setups = 4
			for range setups {
				go func() { errs <- run(ctx, env(url)) }()
			}
			for range setups {
				if err := <-errs; err != nil {
					t.Errorf("run: %v", err)
				}
			}

			conn := testdb.Connect(t, url)
			if got := texts(t, conn, "SELECT count(*)::text FROM users"); !slices.Equal(got, []string{"5000"}) {
				t.Errorf("users = %s, want 5000", got)
			}
		})
	}
}

func TestRunNamesFailedMigration(t *testing.T) {
	t.Parallel()

	url := testdb.New(t)
	blockFirstMigration(t, testdb.Connect(t, url))

	err := run(t.Context(), env(url))
	if err == nil {
		t.Fatal("run succeeded, want an error")
	}
	if !strings.Contains(err.Error(), firstMigration) {
		t.Errorf("error = %q, want it to name %s", err, firstMigration)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("error = %q, want it to wrap the PostgreSQL error", err)
	}
	if pgErr.Code != duplicateTable {
		t.Errorf("SQLSTATE = %s, want %s", pgErr.Code, duplicateTable)
	}
}

func TestRunRecoversFromFailedMigration(t *testing.T) {
	t.Parallel()

	url := testdb.New(t)
	conn := testdb.Connect(t, url)
	blockFirstMigration(t, conn)

	if err := run(t.Context(), env(url)); err == nil {
		t.Fatal("run succeeded, want an error")
	}
	// The migration creates users before it reaches the table that fails.
	if got, want := columns(t, conn), []string{"shopping_events.id integer optional"}; !slices.Equal(got, want) {
		t.Errorf("columns after the failure:\n got %q\nwant %q", got, want)
	}

	if _, err := conn.Exec(t.Context(), "DROP TABLE shopping_events"); err != nil {
		t.Fatalf("remove the conflicting table: %v", err)
	}
	if err := run(t.Context(), env(url)); err != nil {
		t.Errorf("run after removing the cause: %v", err)
	}
}

func TestExitCode(t *testing.T) {
	t.Parallel()

	t.Run("success", func(t *testing.T) {
		t.Parallel()

		if code, output := runProgram(t, testdb.New(t)); code != 0 {
			t.Errorf("exit code = %d, want 0, output:\n%s", code, output)
		}
	})

	t.Run("failed migration", func(t *testing.T) {
		t.Parallel()

		url := testdb.New(t)
		blockFirstMigration(t, testdb.Connect(t, url))

		code, output := runProgram(t, url)
		if code != 1 {
			t.Errorf("exit code = %d, want 1", code)
		}
		for _, want := range []string{firstMigration, duplicateTable} {
			if !strings.Contains(output, want) {
				t.Errorf("output doesn't contain %s:\n%s", want, output)
			}
		}
	})
}

// blockFirstMigration creates a table that the first migration also wants to create.
func blockFirstMigration(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	if _, err := conn.Exec(t.Context(), "CREATE TABLE shopping_events (id integer)"); err != nil {
		t.Fatalf("create a conflicting table: %v", err)
	}
}

// runProgram runs setup as a separate process and returns its exit code and output.
func runProgram(t *testing.T, databaseURL string) (int, string) {
	t.Helper()

	program, err := os.Executable()
	if err != nil {
		t.Fatalf("find the test program: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), program)
	cmd.Env = append(os.Environ(), "RUN_AS_SETUP=1", "DATABASE_URL="+databaseURL)
	output, err := cmd.CombinedOutput()

	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatalf("start setup: %v", err)
	}
	return cmd.ProcessState.ExitCode(), string(output)
}

// checkSameRows reports only the first difference, because there are thousands of rows.
func checkSameRows(t *testing.T, name string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %d rows, want %d", name, len(got), len(want))
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s changed:\n got %s\nwant %s", name, got[i], want[i])
			return
		}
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
