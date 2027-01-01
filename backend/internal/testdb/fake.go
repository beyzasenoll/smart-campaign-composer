package testdb

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Fake answers at once, without a connection. Tests with a fake clock need it, because a real connection brings
// goroutines of its own. It knows one person, called Ada, who lives in Istanbul and can be reached by SMS and
// email.
type Fake struct {
	Err   error // the answer to every query
	Empty bool  // nobody can be reached
	Hangs bool  // queries for several rows end only with their context
}

// Ping implements api.Database.
func (f Fake) Ping(context.Context) error { return f.Err }

// Query returns the city or the person, whichever the query is about.
func (f Fake) Query(ctx context.Context, sql string, _ ...any) (pgx.Rows, error) {
	if f.Hangs {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if strings.Contains(sql, "DISTINCT city") {
		return &fakeRows{values: []string{"Istanbul"}}, f.Err
	}
	return &fakeRows{values: []string{"Ada", "Istanbul", "+900000000001", "ada@example.com"}, done: f.Empty}, f.Err
}

// QueryRow returns a row in which every number is 1.
func (f Fake) QueryRow(context.Context, string, ...any) pgx.Row {
	return &fakeRows{err: f.Err}
}

// Begin never succeeds, because transactions need a real database.
func (f Fake) Begin(ctx context.Context) (pgx.Tx, error) {
	if f.Hangs {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, cmp.Or(f.Err, errors.ErrUnsupported)
}

// fakeRows is one row. Every number in it is 1. The methods of pgx.Rows that aren't here would panic.
type fakeRows struct {
	pgx.Rows
	values []string
	done   bool
	err    error
}

func (r *fakeRows) Next() bool {
	first := !r.done
	r.done = true
	return first
}

func (r *fakeRows) Scan(targets ...any) error {
	texts := r.values
	for _, target := range targets {
		switch target := target.(type) {
		case *string:
			*target, texts = texts[0], texts[1:]
		case *int:
			*target = 1
		case *int64:
			*target = 1
		}
	}
	return r.err
}

func (*fakeRows) Close()     {}
func (*fakeRows) Err() error { return nil }
