package database_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
)

func TestParseURL(t *testing.T) {
	t.Parallel()

	if _, err := database.ParseURL("postgres://app:secret@localhost:5432/app"); err != nil {
		t.Errorf("valid URL: %v", err)
	}

	tests := []struct {
		name string
		url  string
		want string
	}{
		{"not set", "", "DATABASE_URL is not set"},
		{"not valid", "postgres://planted-user:planted-password@planted-host:port/planted-db", "DATABASE_URL is not a valid PostgreSQL URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := database.ParseURL(tt.url)
			if err == nil || err.Error() != tt.want {
				t.Errorf("error = %v, want %s", err, tt.want)
			}
		})
	}
}

func TestParseURLConnectTimeout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want time.Duration
	}{
		{"default", "postgres://app:secret@localhost:5432/app", 2 * time.Second},
		{"from the URL", "postgres://app:secret@localhost:5432/app?connect_timeout=7", 7 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config, err := database.ParseURL(tt.url)
			if err != nil {
				t.Fatalf("ParseURL: %v", err)
			}
			if got := config.ConnConfig.ConnectTimeout; got != tt.want {
				t.Errorf("connect timeout = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestReason(t *testing.T) {
	t.Parallel()

	// Nothing listens on port 1.
	_, refused := pgx.Connect(t.Context(), "postgres://planted-user:planted-password@127.0.0.1:1/planted-db")
	address := &net.TCPAddr{IP: net.IPv4(10, 0, 0, 7), Port: 5432}

	tests := []struct {
		name string
		err  error
		want string
	}{
		{"refused", refused, "connection refused"},
		{"no answer", fmt.Errorf("planted-host: %w", context.DeadlineExceeded), "no answer in time"},
		{"unknown host", &net.DNSError{Err: "no such host", Name: "planted-host"}, "host name not found"},
		{"login refused", &pgconn.PgError{Code: "28P01", Message: `password authentication failed for user "planted-user"`}, "PostgreSQL error (SQLSTATE 28P01)"},
		{"connection lost", &net.OpError{Op: "read", Addr: address, Err: syscall.ECONNRESET}, "connection reset by peer"},
		{"connection closed", fmt.Errorf("planted-host: %w", io.ErrUnexpectedEOF), "connection closed"},
		{"anything else", errors.New("planted-host is broken"), "connection failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := database.Reason(tt.err); got != tt.want {
				t.Errorf("reason = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSafeError(t *testing.T) {
	t.Parallel()

	_, refused := pgx.Connect(t.Context(), "postgres://planted-user:planted-password@127.0.0.1:1/planted-db")
	got := database.SafeError(fmt.Errorf("apply migrations: %w", refused)).Error()
	if want := "connect to the database: connection refused"; got != want {
		t.Errorf("connection error = %q, want %q", got, want)
	}

	migration := fmt.Errorf("apply migration 1.sql: %w", &pgconn.PgError{Code: "42P07"})
	if got := database.SafeError(migration); got != migration {
		t.Errorf("other error = %v, want it unchanged", got)
	}
	if strings.Contains(got, "planted") {
		t.Errorf("connection details in %q", got)
	}
}
