package segment_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

const (
	brief         = "Remind my secret shoppers"
	invalidAnswer = `{"answer":"rule","rule":{"conditions":[{"field":"city","operator":"in","cities":["secret city"]}]}}`
)

// reply is what the fake model does in one attempt.
type reply struct {
	answer string
	err    error
	after  time.Duration
	never  bool // waits until it is canceled
}

// fakeModel gives one reply per attempt and remembers what it was asked.
type fakeModel struct {
	replies  []reply
	requests []segment.Request
}

func (m *fakeModel) ProposeAudience(ctx context.Context, request segment.Request) ([]byte, error) {
	m.requests = append(m.requests, request)
	if len(m.requests) > len(m.replies) {
		return nil, errors.New("the model was asked too often")
	}
	r := m.replies[len(m.requests)-1]
	var answered <-chan time.Time // blocks forever if nil
	if !r.never {
		answered = time.After(r.after)
	}
	select {
	case <-answered:
		return []byte(r.answer), r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// These tests use a fake clock. A real connection would bring goroutines of its own, which now and then crash
// such a test, so the database is fake too.
func TestProposeTimeLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		replies []reply
		want    time.Duration
		wantErr error
	}{
		{"never answers", []reply{{never: true}}, 30 * time.Second, segment.ErrModelTimeout},
		{"both attempts share the time", []reply{{answer: invalidAnswer, after: 20 * time.Second}, {never: true}}, 30 * time.Second, segment.ErrModelTimeout},
		{"slow answer", []reply{{answer: everyone, after: 29 * time.Second}}, 29 * time.Second, nil},
		{"two slow answers", []reply{{answer: invalidAnswer, after: 20 * time.Second}, {answer: everyone, after: 9 * time.Second}}, 29 * time.Second, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				got, err := segment.Propose(t.Context(), fakeDatabase{}, &fakeModel{replies: tt.replies}, brief, time.Now())
				if took := time.Since(start); took != tt.want {
					t.Errorf("took %v, want %v", took, tt.want)
				}
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("error = %v, want %v", err, tt.wantErr)
				}
				if hasAudience := got.Audience.Matching > 0; hasAudience != (tt.wantErr == nil) {
					t.Errorf("proposal = %+v with error %v", got, err)
				}
			})
		})
	}
}

func TestProposeStopsWhenTheMarketerLeaves(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, leave := context.WithCancel(t.Context())
		time.AfterFunc(5*time.Second, leave)
		start := time.Now()
		_, err := segment.Propose(ctx, fakeDatabase{}, &fakeModel{replies: []reply{{never: true}}}, brief, time.Now())
		if !errors.Is(err, context.Canceled) || time.Since(start) != 5*time.Second {
			t.Errorf("error = %v after %v, want canceled after 5s", err, time.Since(start))
		}
	})
}

// fakeDatabase knows one city with one person, and answers at once.
type fakeDatabase struct{}

func (fakeDatabase) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return &fakeRows{}, nil
}

func (fakeDatabase) QueryRow(context.Context, string, ...any) pgx.Row { return fakeRow{} }

// fakeRows is a list with the one city. The methods of pgx.Rows that aren't here would panic.
type fakeRows struct {
	pgx.Rows
	read bool
}

func (r *fakeRows) Next() bool {
	first := !r.read
	r.read = true
	return first
}

func (r *fakeRows) Scan(targets ...any) error {
	*targets[0].(*string) = "Istanbul"
	return nil
}

func (*fakeRows) Close()     {}
func (*fakeRows) Err() error { return nil }

// fakeRow is a row in which every number is 1.
type fakeRow struct{}

func (fakeRow) Scan(targets ...any) error {
	for _, target := range targets {
		*target.(*int) = 1
	}
	return nil
}
