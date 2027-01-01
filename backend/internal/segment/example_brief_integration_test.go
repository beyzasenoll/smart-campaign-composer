//go:build integration

package segment_test

import (
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/seed"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

// history is what the example brief needs to know about a person. A zero time means never.
type history struct {
	latestCart     time.Time
	latestPurchase time.Time
}

// The example brief is in docs/requirements.md. "Without buying" can mean several things. We chose
// "not since the latest cart addition". See A-5 in assumptions.md.
func TestCountExampleBriefOnFakeData(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	if _, err := seed.Fill(t.Context(), conn, now); err != nil {
		t.Fatalf("Fill: %v", err)
	}
	users, events := seed.Generate(now)
	monthAgo := now.Add(-30 * day)

	// count calculates the audience from the generated data, without the database and the rule.
	count := func(withoutBuying func(history) bool) segment.Audience {
		return countInGo(users, events, func(u seed.User, h history) bool {
			return u.City == "Istanbul" && !h.latestCart.Before(monthAgo) && withoutBuying(h)
		})
	}
	find := func(conditions ...string) segment.Audience {
		r, err := segment.Parse([]byte(rule(conditions...)), knownCities)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		got, err := segment.Count(t.Context(), conn, r, now)
		if err != nil {
			t.Fatalf("Count: %v", err)
		}
		return got
	}

	chosen := find(inIstanbul, recentCart, notBought)
	if want := count(func(h history) bool { return h.latestPurchase.Before(h.latestCart) }); chosen != want {
		t.Errorf("audience = %+v, want %+v", chosen, want)
	}
	// Equal numbers prove little if they are zero or if everyone can be reached.
	if chosen.BySMS == 0 || chosen.ByEmail == 0 || chosen.BySMS == chosen.ByEmail || chosen.Reachable == chosen.Matching {
		t.Errorf("audience = %+v, want people on both channels and some who can't be reached", chosen)
	}

	// The texts are checked for exactly the people who were counted.
	r, err := segment.Parse([]byte(rule(inIstanbul, recentCart, notBought)), knownCities)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	people, err := segment.Recipients(t.Context(), conn, r, now)
	if err != nil {
		t.Fatalf("Recipients: %v", err)
	}
	bySMS, byEmail := 0, 0
	for _, g := range segment.Groups(people) {
		bySMS += g.BySMS
		byEmail += g.ByEmail
	}
	if bySMS != chosen.BySMS || byEmail != chosen.ByEmail {
		t.Errorf("recipients = %d by SMS and %d by email, want %d and %d", bySMS, byEmail, chosen.BySMS, chosen.ByEmail)
	}

	for _, other := range []struct {
		meaning       string
		conditions    []string
		withoutBuying func(history) bool
	}{
		{
			"never bought",
			[]string{inIstanbul, recentCart, operator("last_purchase", "never", "")},
			func(h history) bool { return h.latestPurchase.IsZero() },
		},
		{
			"not bought in the same 30 days",
			[]string{inIstanbul, recentCart, operator("last_purchase", "not_within_days", `,"days":30`)},
			func(h history) bool { return h.latestPurchase.Before(monthAgo) },
		},
		{
			"ignored",
			[]string{inIstanbul, recentCart},
			func(history) bool { return true },
		},
	} {
		t.Run(other.meaning, func(t *testing.T) {
			got, want := find(other.conditions...), count(other.withoutBuying)
			if got != want {
				t.Errorf("audience = %+v, want %+v", got, want)
			}
			if got.Matching == chosen.Matching {
				t.Errorf("%d people match, the same as for the meaning we chose", got.Matching)
			}
		})
	}
}

func countInGo(users []seed.User, events []seed.Event, matches func(seed.User, history) bool) segment.Audience {
	histories := map[int64]history{}
	for _, e := range events {
		h := histories[e.UserID]
		switch {
		case e.Kind == seed.CartAdd && e.OccurredAt.After(h.latestCart):
			h.latestCart = e.OccurredAt
		case e.Kind == seed.Purchase && e.OccurredAt.After(h.latestPurchase):
			h.latestPurchase = e.OccurredAt
		}
		histories[e.UserID] = h
	}

	var a segment.Audience
	for _, u := range users {
		if !matches(u, histories[u.ID]) {
			continue
		}
		a.Matching++
		sms := u.SMSConsent && u.Phone != ""
		email := u.EmailConsent && u.Email != ""
		if sms {
			a.BySMS++
		}
		if email {
			a.ByEmail++
		}
		if sms || email {
			a.Reachable++
		}
	}
	return a
}
