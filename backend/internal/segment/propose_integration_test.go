//go:build integration

package segment_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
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

func TestProposeUsesValidAnswer(t *testing.T) {
	t.Parallel()

	conn := connectWithThreePeople(t)
	tests := []struct {
		name     string
		answer   string
		wantType segment.AnswerType
		want     segment.Audience
	}{
		{"rule", ruleAnswer(inIstanbul), segment.AnswerRule, segment.Audience{Matching: 2, Reachable: 1, BySMS: 1}},
		{"everyone", everyone, segment.AnswerEveryone, segment.Audience{Matching: 3, Reachable: 2, BySMS: 1, ByEmail: 1}},
		{"unsupported", cannotFilterBy(`"secret shoppers"`), segment.AnswerUnsupported, segment.Audience{}},
		{"no audience", noAudience, segment.AnswerNoAudience, segment.Audience{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := &fakeModel{replies: []reply{{answer: tt.answer}}}
			got, err := segment.Propose(t.Context(), conn, model, brief, now)
			if err != nil {
				t.Fatalf("Propose: %v", err)
			}
			if !slices.Equal(got.Cities, []string{"Ankara", "Istanbul"}) {
				t.Errorf("cities = %q, want the ones in the database", got.Cities)
			}
			if got.Type != tt.wantType || got.Audience != tt.want {
				t.Errorf("proposal = %+v, want %s with %+v", got, tt.wantType, tt.want)
			}
			want := []segment.Request{{Brief: brief, Cities: []string{"Ankara", "Istanbul"}}}
			if !reflect.DeepEqual(model.requests, want) {
				t.Errorf("requests = %+v, want %+v", model.requests, want)
			}
		})
	}
}

func TestProposeAsksOnceMoreAfterInvalidAnswer(t *testing.T) {
	t.Parallel()

	conn := connectWithThreePeople(t)
	model := &fakeModel{replies: []reply{{answer: invalidAnswer}, {answer: ruleAnswer(inIstanbul)}}}
	got, err := segment.Propose(t.Context(), conn, model, brief, now)
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if want := (segment.Audience{Matching: 2, Reachable: 1, BySMS: 1}); got.Audience != want {
		t.Errorf("audience = %+v, want %+v", got.Audience, want)
	}
	if len(model.requests) != 2 {
		t.Fatalf("the model was asked %d times, want 2", len(model.requests))
	}
	second := model.requests[1]
	if second.Brief != brief || !slices.Equal(second.Cities, []string{"Ankara", "Istanbul"}) {
		t.Errorf("second request = %+v, want the same brief and cities", second)
	}
	if second.Rejected == nil || string(second.Rejected.Answer) != invalidAnswer ||
		!strings.Contains(second.Rejected.Reason, `condition 1: city "secret city" is unknown`) {
		t.Errorf("rejection = %+v, want the first answer and what was wrong with it", second.Rejected)
	}
}

// Our code can't judge what a brief means. But when it names a city that the audience ignores, the
// message would reach far too many people.
func TestProposeRejectsAudienceThatIgnoresACity(t *testing.T) {
	t.Parallel()

	conn := connectWithThreePeople(t)
	inAnkara := cityIn(`"Ankara"`)
	notInIstanbul := operator("city", "not_in", `,"cities":["Istanbul"]`)
	tests := []struct {
		name   string
		brief  string
		answer string
		want   string // the city that is missing, or empty if the answer is fine
	}{
		{"everyone", "Remind customers in Istanbul", everyone, "Istanbul"},
		{"rule without a city", "Remind customers in Istanbul who left a cart", ruleAnswer(recentCart), "Istanbul"},
		{"another city", "Remind customers in Istanbul", ruleAnswer(inAnkara), "Istanbul"},
		{"one of two cities", "Remind customers in Istanbul or Ankara", ruleAnswer(inIstanbul), "Ankara"},
		{"Turkish", "İstanbul'daki müşterilere hatırlat", everyone, "Istanbul"},
		{"capital letters", "REMIND CUSTOMERS IN ISTANBUL", everyone, "Istanbul"},
		{"with an ending", "Istanbulites get 30% off", everyone, "Istanbul"},

		{"city used", "Remind customers in İstanbul", ruleAnswer(inIstanbul), ""},
		{"city excluded", "Remind customers outside Istanbul", ruleAnswer(notInIstanbul), ""},
		{"no city named", "Remind all customers", everyone, ""},
		{"city inside another word", "Remind all customers of NewAnkara", everyone, ""},
		{"no audience", "Our shop in Istanbul is open", noAudience, ""},
		{"unsupported", "Remind women in Istanbul", cannotFilterBy(`"women"`), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := &fakeModel{replies: []reply{{answer: tt.answer}, {answer: tt.answer}}}
			got, err := segment.Propose(t.Context(), conn, model, tt.brief, now)
			if tt.want == "" {
				if err != nil || len(model.requests) != 1 {
					t.Errorf("error = %v after %d attempts, want the first answer", err, len(model.requests))
				}
				return
			}
			if !errors.Is(err, segment.ErrInvalidAnswer) || !reflect.DeepEqual(got, segment.Proposal{}) {
				t.Errorf("Propose = %+v, %v, want an error and no audience", got, err)
			}
			if len(model.requests) != 2 || !strings.Contains(model.requests[1].Rejected.Reason, `names the city "`+tt.want+`"`) {
				t.Errorf("requests = %+v, want a second one that names %s", model.requests, tt.want)
			}
		})
	}
}

func TestProposeWithoutUsableAnswer(t *testing.T) {
	t.Parallel()

	conn := connectWithThreePeople(t)
	failure := errors.New("POST /v1/messages: secret-key: secret shoppers")
	tests := []struct {
		name         string
		replies      []reply
		want         error
		wantAttempts int
	}{
		{"invalid twice", []reply{{answer: invalidAnswer}, {answer: invalidAnswer}}, segment.ErrInvalidAnswer, 2},
		{"failure", []reply{{err: failure}}, segment.ErrModelFailed, 1},
		{"invalid, then a failure", []reply{{answer: invalidAnswer}, {err: failure}}, segment.ErrModelFailed, 2},
		{"failure with an answer", []reply{{answer: everyone, err: failure}}, segment.ErrModelFailed, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := &fakeModel{replies: tt.replies}
			got, err := segment.Propose(t.Context(), conn, model, brief, now)
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if !reflect.DeepEqual(got, segment.Proposal{}) {
				t.Errorf("proposal = %+v with the error, want an empty one", got)
			}
			if len(model.requests) != tt.wantAttempts {
				t.Errorf("the model was asked %d times, want %d", len(model.requests), tt.wantAttempts)
			}
			// The error is logged. Not even errors.Is, or a log that prints every field, may find more in it.
			if errors.Is(err, failure) || strings.Contains(fmt.Sprintf("%v %+v %#v", err, err, err), "secret") {
				t.Errorf("error = %#v, which reveals the brief, the answer or the model's own error", err)
			}
		})
	}
}

// These tests use a fake clock. The database is real, but takes no time on that clock.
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

			conn := connectWithThreePeople(t)
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				got, err := segment.Propose(t.Context(), conn, &fakeModel{replies: tt.replies}, brief, now)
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

	conn := connectWithThreePeople(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, leave := context.WithCancel(t.Context())
		time.AfterFunc(5*time.Second, leave)
		start := time.Now()
		_, err := segment.Propose(ctx, conn, &fakeModel{replies: []reply{{never: true}}}, brief, now)
		if !errors.Is(err, context.Canceled) || time.Since(start) != 5*time.Second {
			t.Errorf("error = %v after %v, want canceled after 5s", err, time.Since(start))
		}
	})
}

// connectWithThreePeople adds two people in Istanbul and one in Ankara. One in each city is reachable.
func connectWithThreePeople(t *testing.T) *pgx.Conn {
	t.Helper()
	conn := testdb.ConnectWithTables(t)
	addPeople(t, conn,
		person{sms: channel{agreed: true, contact: "+900000000001"}},
		person{sms: channel{contact: "+900000000002"}, email: channel{agreed: true}},
		person{city: "Ankara", email: channel{agreed: true, contact: "test@example.com"}},
	)
	return conn
}
