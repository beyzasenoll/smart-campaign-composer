// Package database reads the database address and describes connection problems without revealing
// it. The errors from pgx name the user, database and address, and don't always hide the password.
package database

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// connectTimeout limits one attempt to connect. Without it, pgxpool waits up to two minutes, and
// attempts that hang fill the pool even after the database is back.
const connectTimeout = 2 * time.Second

// ParseURL reads the value of DATABASE_URL. A connect_timeout in the URL replaces the default.
func ParseURL(url string) (*pgxpool.Config, error) {
	if url == "" {
		return nil, errors.New("DATABASE_URL is not set")
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("DATABASE_URL is not a valid PostgreSQL URL")
	}
	if config.ConnConfig.ConnectTimeout == 0 {
		config.ConnConfig.ConnectTimeout = connectTimeout
	}
	return config, nil
}

// Reason describes why the database can't be used, without connection details.
func Reason(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "no answer in time"
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		// The message can contain the user or the database, the code can't.
		return fmt.Sprintf("PostgreSQL error (SQLSTATE %s)", pgErr.Code)
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return "host name not found"
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return errno.Error() // such as "connection refused"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "connection closed"
	}
	return "connection failed"
}

// SafeError hides connection details in connection errors and returns other errors unchanged.
func SafeError(err error) error {
	_, connecting := errors.AsType[*pgconn.ConnectError](err)
	_, connected := errors.AsType[*net.OpError](err)
	if connecting || connected {
		return fmt.Errorf("connect to the database: %s", Reason(err))
	}
	return err
}
