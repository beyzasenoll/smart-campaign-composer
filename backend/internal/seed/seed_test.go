package seed_test

import (
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

func TestGenerateSpecialCases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		matches func(seed.User) bool
	}{
		{"consent to SMS and email", func(u seed.User) bool { return u.SMSConsent && u.EmailConsent }},
		{"consent to SMS only", func(u seed.User) bool { return u.SMSConsent && !u.EmailConsent }},
		{"consent to email only", func(u seed.User) bool { return !u.SMSConsent && u.EmailConsent }},
		{"no consent", func(u seed.User) bool { return !u.SMSConsent && !u.EmailConsent }},
		{"phone and email", func(u seed.User) bool { return u.Phone != "" && u.Email != "" }},
		{"no phone", func(u seed.User) bool { return u.Phone == "" && u.Email != "" }},
		{"no email", func(u seed.User) bool { return u.Email == "" && u.Phone != "" }},
		{"no phone and no email", func(u seed.User) bool { return u.Phone == "" && u.Email == "" }},
		{"consent to SMS without a phone", func(u seed.User) bool { return u.SMSConsent && u.Phone == "" }},
		{"consent to email without an email", func(u seed.User) bool { return u.EmailConsent && u.Email == "" }},
		{"first name with ş", func(u seed.User) bool { return strings.Contains(u.FirstName, "ş") }},
		{"first name with ğ", func(u seed.User) bool { return strings.Contains(u.FirstName, "ğ") }},
		{"first name of at least 20 characters", func(u seed.User) bool { return utf8.RuneCountInString(u.FirstName) >= 20 }},
	}

	users, _ := seed.Generate(today)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			count := 0
			for _, u := range users {
				if tt.matches(u) {
					count++
				}
			}
			t.Logf("%d users", count)
			if count == 0 {
				t.Error("no user matches")
			}
		})
	}
}

// Nobody can receive a message at these addresses: example.com is reserved for examples, and Turkish
// phone numbers never start with a zero after the country code.
func TestGenerateSafeContactDetails(t *testing.T) {
	t.Parallel()

	safeEmail := regexp.MustCompile(`^[a-z0-9-]+@example\.com$`)
	safePhone := regexp.MustCompile(`^\+90000[0-9]{7}$`)

	users, _ := seed.Generate(today)
	emails := make(map[string]bool)
	phones := make(map[string]bool)
	for _, u := range users {
		if u.Email != "" {
			if !safeEmail.MatchString(u.Email) || emails[u.Email] {
				t.Fatalf("user %d has the email %q, want a different one for everyone, at example.com", u.ID, u.Email)
			}
			emails[u.Email] = true
		}
		if u.Phone != "" {
			if !safePhone.MatchString(u.Phone) || phones[u.Phone] {
				t.Fatalf("user %d has the phone %q, want a different one for everyone, starting with +90000", u.ID, u.Phone)
			}
			phones[u.Phone] = true
		}
	}
	if len(emails) == 0 || len(phones) == 0 {
		t.Errorf("%d emails and %d phones, want some of both", len(emails), len(phones))
	}
}

func TestGenerateSameDay(t *testing.T) {
	t.Parallel()

	istanbul := time.FixedZone("Istanbul", 3*60*60)
	tests := []struct {
		name string
		at   time.Time
	}{
		{"same moment", today},
		{"end of the day", today.Add(24*time.Hour - time.Nanosecond)},
		{"already the next day in Istanbul", time.Date(2026, 3, 16, 1, 0, 0, 0, istanbul)},
	}

	wantUsers, wantEvents := seed.Generate(today)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			users, events := seed.Generate(tt.at)
			checkSameData(t, users, wantUsers, events, wantEvents)
		})
	}
}

func TestGenerateLaterDay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		days int
	}{
		{"next day", 1},
		{"after the end of a month", 45},
		{"after 29 February 2028", 800},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			wantUsers, wantEvents := seed.Generate(today)
			for i := range wantUsers {
				wantUsers[i].SignupDate = wantUsers[i].SignupDate.AddDate(0, 0, tt.days)
			}
			for i := range wantEvents {
				wantEvents[i].OccurredAt = wantEvents[i].OccurredAt.AddDate(0, 0, tt.days)
			}

			users, events := seed.Generate(today.AddDate(0, 0, tt.days))
			checkSameData(t, users, wantUsers, events, wantEvents)
		})
	}
}

// checkSameData reports only the first difference, because there are thousands of rows.
func checkSameData(t *testing.T, users, wantUsers []seed.User, events, wantEvents []seed.Event) {
	t.Helper()

	if len(users) != len(wantUsers) || len(events) != len(wantEvents) {
		t.Fatalf("%d users and %d events, want %d and %d", len(users), len(events), len(wantUsers), len(wantEvents))
	}
	for i, want := range wantUsers {
		got := users[i]
		sameDate := got.SignupDate.Equal(want.SignupDate)
		got.SignupDate = want.SignupDate
		if !sameDate || got != want {
			t.Errorf("user %d:\n got %+v\nwant %+v", i, users[i], want)
			break
		}
	}
	for i, want := range wantEvents {
		got := events[i]
		sameTime := got.OccurredAt.Equal(want.OccurredAt)
		got.OccurredAt = want.OccurredAt
		if !sameTime || got != want {
			t.Errorf("event %d:\n got %+v\nwant %+v", i, events[i], want)
			break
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
