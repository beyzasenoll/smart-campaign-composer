//go:build integration

package segment_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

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

// The model itself can notice that its answer is unusable, for example because it was cut off.
func TestProposeAsksOnceMoreAfterUnusableAnswer(t *testing.T) {
	t.Parallel()

	rejection := &segment.Rejection{Answer: []byte(`{"answer":"ru`), Reason: "cut off"}
	model := &fakeModel{replies: []reply{{err: rejection}, {answer: everyone}}}
	got, err := segment.Propose(t.Context(), connectWithThreePeople(t), model, brief, now)
	if err != nil || got.Type != segment.AnswerEveryone {
		t.Errorf("Propose = %+v, %v, want the second answer", got, err)
	}
	if len(model.requests) != 2 || !reflect.DeepEqual(model.requests[1].Rejected, rejection) {
		t.Errorf("requests = %+v, want a second one with the rejection", model.requests)
	}
}

// Our code can't judge what a brief means. But when it names a city that the audience ignores, the
// message could reach far too many people. So the model has to say that the city isn't about the audience.
func TestProposeChecksCitiesInTheBrief(t *testing.T) {
	t.Parallel()

	conn := connectWithThreePeople(t)
	inAnkara := cityIn(`"Ankara"`)
	notInIstanbul := operator("city", "not_in", `,"cities":["Istanbul"]`)
	tests := []struct {
		name   string
		brief  string
		answer string
		want   string // what is wrong, or empty if the answer is fine
	}{
		{"everyone", "Remind customers in Istanbul", everyone, ignored("Istanbul")},
		{"rule without a city", "Remind customers in Istanbul who left a cart", ruleAnswer(recentCart), ignored("Istanbul")},
		{"another city", "Remind customers in Istanbul", ruleAnswer(inAnkara), ignored("Istanbul")},
		{"one of two cities", "Remind customers in Istanbul or Ankara", ruleAnswer(inIstanbul), ignored("Ankara")},
		{"Turkish", "İstanbul'daki müşterilere hatırlat", everyone, ignored("Istanbul")},
		{"capital letters", "REMIND CUSTOMERS IN ISTANBUL", everyone, ignored("Istanbul")},
		{"one of two cities listed", "Remind everyone in Ankara about Istanbul", withOtherCities(everyone, `"Istanbul"`), ignored("Ankara")},
		{"listed city isn't in the brief", "Remind everyone", withOtherCities(everyone, `"Istanbul"`), `"Istanbul", which isn't in the brief`},
		{"listed city is only part of a word", "Remind all customers of NewAnkara", withOtherCities(everyone, `"Ankara"`), `"Ankara", which isn't in the brief`},

		{"city listed", "Tell everyone about our new shop in Istanbul", withOtherCities(everyone, `"Istanbul"`), ""},
		{"city used and another one listed", "Tell customers in Istanbul about our shop in Ankara", withOtherCities(ruleAnswer(inIstanbul), `"Ankara"`), ""},

		{"city used", "Remind customers in İstanbul", ruleAnswer(inIstanbul), ""},
		{"city excluded", "Remind customers outside Istanbul", ruleAnswer(notInIstanbul), ""},
		{"no city named", "Remind all customers", everyone, ""},
		{"city inside another word", "Remind all customers of NewAnkara", everyone, ""},
		{"no audience", "Our shop in Istanbul is open", noAudience, ""},
		{"longer word", "Remind all Istanbulites", everyone, ""},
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
			if len(model.requests) != 2 || !strings.Contains(model.requests[1].Rejected.Reason, tt.want) {
				t.Errorf("requests = %+v, want a second one that says %q", model.requests, tt.want)
			}
		})
	}
}

func ignored(city string) string {
	return fmt.Sprintf("names the city %q, but", city)
}

func TestProposeWithoutUsableAnswer(t *testing.T) {
	t.Parallel()

	conn := connectWithThreePeople(t)
	failure := errors.New("POST /v1/messages: secret-key: secret shoppers")
	unusable := &segment.Rejection{Answer: []byte("secret shoppers"), Reason: "secret"}
	tests := []struct {
		name         string
		replies      []reply
		want         error
		wantAttempts int
	}{
		{"invalid twice", []reply{{answer: invalidAnswer}, {answer: invalidAnswer}}, segment.ErrInvalidAnswer, 2},
		{"failure", []reply{{err: failure}}, segment.ErrModelFailed, 1},
		{"invalid, then a failure", []reply{{answer: invalidAnswer}, {err: failure}}, segment.ErrModelFailed, 2},
		{"refused", []reply{{err: segment.ErrRefused}}, segment.ErrRefused, 1},
		{"invalid, then refused", []reply{{answer: invalidAnswer}, {err: segment.ErrRefused}}, segment.ErrRefused, 2},
		{"refused with a reason", []reply{{err: fmt.Errorf("secret shoppers: %w", segment.ErrRefused)}}, segment.ErrRefused, 1},
		{"unusable twice", []reply{{err: unusable}, {err: unusable}}, segment.ErrInvalidAnswer, 2},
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
