// Package testdb gives each integration test its own empty PostgreSQL database.
package testdb

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/beyzasenoll/smart-campaign-composer/backend/migrations"
)

// New creates an empty database, removes it when the test ends, and returns its URL. It needs the
// server started by `make test`, and fails instead of skipping when there is none.
func New(t testing.TB) string {
	t.Helper()

	serverURL := os.Getenv("TEST_DATABASE_URL")
	if serverURL == "" {
		t.Fatal("TEST_DATABASE_URL is not set, run the integration tests with `make test`")
	}
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}

	name := fmt.Sprintf("test_%016x", rand.Uint64())
	server := Connect(t, serverURL)
	if _, err := server.Exec(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		// t.Context() is already canceled here. FORCE closes connections the test left open.
		if _, err := server.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	u.Path = "/" + name
	// On a busy computer, connecting can take longer than the two seconds in package database.
	query := u.Query()
	query.Set("connect_timeout", "60")
	u.RawQuery = query.Encode()
	return u.String()
}

// ConnectWithTables connects to a new database that has tables but no rows.
func ConnectWithTables(t testing.TB) *pgx.Conn {
	t.Helper()

	conn := Connect(t, New(t))
	db := stdlib.OpenDB(*conn.Config())
	defer db.Close()
	if err := migrations.Up(t.Context(), db); err != nil {
		t.Fatalf("create tables: %v", err)
	}
	return conn
}

// Connect opens a connection that closes when the test ends.
func Connect(t testing.TB, databaseURL string) *pgx.Conn {
	t.Helper()

	conn, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatalf("connect to the test database: %v", err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}
