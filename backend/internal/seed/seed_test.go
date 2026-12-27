package seed_test

import (
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/seed"
)

var today = time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)

func TestGenerateUsers(t *testing.T) {
	t.Parallel()

	users, events := seed.Generate(today)

	if len(users) != 5000 {
		t.Errorf("users = %d, want 5000", len(users))
	}
	ids := make(map[int64]bool)
	for _, u := range users {
		ids[u.ID] = true
	}
	if len(ids) != len(users) {
		t.Errorf("different user IDs = %d, want %d", len(ids), len(users))
	}

	kinds := make(map[string]int)
	hasEvents := make(map[int64]bool)
	for _, e := range events {
		kinds[e.Kind]++
		hasEvents[e.UserID] = true
	}
	if len(kinds) != 2 || kinds[seed.CartAdd] == 0 || kinds[seed.Purchase] == 0 {
		t.Errorf("events by kind = %v, want both kinds and no others", kinds)
	}
	// About 10% of 5,000.
	if without := len(users) - len(hasEvents); without < 400 || without > 600 {
		t.Errorf("users without events = %d, want about 500", without)
	}
}

func TestGenerateEventDates(t *testing.T) {
	t.Parallel()

	users, events := seed.Generate(today)
	if len(events) == 0 {
		t.Fatal("no events")
	}
	signup := make(map[int64]time.Time)
	for _, u := range users {
		if !u.SignupDate.Before(today) {
			t.Errorf("user %d signed up on %s, want before %s", u.ID, u.SignupDate, today)
		}
		signup[u.ID] = u.SignupDate
	}
	for _, e := range events {
		if e.OccurredAt.Before(signup[e.UserID]) || !e.OccurredAt.Before(today) {
			t.Fatalf("user %d has an event at %s, want between signup on %s and %s",
				e.UserID, e.OccurredAt, signup[e.UserID], today)
		}
	}
}

// The example brief asks for people in Istanbul who added to the cart in the last 30 days without
// buying. Every meaning of "without buying" must find enough people, and so must the opposite, or
// a rule that forgets the condition would go unnoticed.
func TestGenerateSuitsExampleCampaign(t *testing.T) {
	t.Parallel()

	users, events := seed.Generate(today)
	lastCart := make(map[int64]time.Time)
	lastPurchase := make(map[int64]time.Time)
	for _, e := range events {
		last := lastCart
		if e.Kind == seed.Purchase {
			last = lastPurchase
		}
		if e.OccurredAt.After(last[e.UserID]) {
			last[e.UserID] = e.OccurredAt
		}
	}

	// The end of the day, when the last 30 days reach back the least.
	windowStart := today.AddDate(0, 0, 1-30)
	matches := make(map[string]int)
	for _, u := range users {
		cart, purchase := lastCart[u.ID], lastPurchase[u.ID]
		if u.City != "Istanbul" || cart.Before(windowStart) || !(u.SMSConsent || u.EmailConsent) {
			continue
		}
		if purchase.Before(cart) {
			matches["no purchase since the latest cart addition"]++
		} else {
			matches["bought after the latest cart addition"]++
		}
		if purchase.Before(windowStart) {
			matches["no purchase in the last 30 days"]++
		}
		if purchase.IsZero() {
			matches["never bought"]++
		}
		if !purchase.IsZero() && purchase.Before(cart) {
			matches["bought, then added to the cart again"]++
			// Here the meanings of "without buying" disagree.
			if !purchase.Before(windowStart) {
				matches["bought and added to the cart again, both in the last 30 days"]++
			}
		}
	}

	for _, want := range []struct {
		group   string
		atLeast int
	}{
		{"no purchase since the latest cart addition", 100},
		{"no purchase in the last 30 days", 100},
		{"never bought", 100},
		{"bought after the latest cart addition", 100},
		{"bought, then added to the cart again", 100},
		{"bought and added to the cart again, both in the last 30 days", 50},
	} {
		got := matches[want.group]
		t.Logf("%s: %d", want.group, got)
		if got < want.atLeast {
			t.Errorf("%s: %d people, want at least %d", want.group, got, want.atLeast)
		}
	}
}
