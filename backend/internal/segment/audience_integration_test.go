//go:build integration

package segment_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

const day = 24 * time.Hour

var (
	now      = time.Date(2026, 3, 15, 10, 30, 0, 0, time.UTC)
	midnight = time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
)

type person struct {
	city   string // Istanbul if empty
	signup string // a year ago if empty
	events []event
	sms    channel
	email  channel
}

type channel struct {
	agreed  bool
	contact string // missing if empty
}

type event struct {
	kind   string
	at     time.Time
	amount string
}

func cart(at time.Time) event                { return event{"cart_add", at, "100"} }
func purchase(at time.Time) event            { return event{"purchase", at, "100"} }
func paid(amount string, at time.Time) event { return event{"purchase", at, amount} }
func with(events ...event) person            { return person{events: events} }
func ago(d time.Duration) time.Time          { return now.Add(-d) }

// Every case has one person, who meets the condition or not.
func TestCountConditions(t *testing.T) {
	t.Parallel()

	const edge = 30 * day
	var (
		cartWithin30      = cartWithin("30")
		boughtWithin30    = operator("last_purchase", "within_days", `,"days":30`)
		notBoughtWithin30 = operator("last_purchase", "not_within_days", `,"days":30`)
		neverBought       = operator("last_purchase", "never", "")
		signedUpWithin30  = operator("signup", "within_days", `,"days":30`)
		signedUpBefore30  = operator("signup", "more_than_days_ago", `,"days":30`)
		spentAtLeast      = operator("total_spent", "at_least", `,"amount":499.90,"days":30`)
		spentAtMost       = operator("total_spent", "at_most", `,"amount":499.90,"days":30`)
	)
	tests := []struct {
		name      string
		condition string
		person    person
		at        time.Time // now if empty
		want      bool
	}{
		{name: "city", condition: inIstanbul, person: person{city: "Istanbul"}, want: true},
		{name: "another city", condition: inIstanbul, person: person{city: "Izmir"}, want: false},
		{name: "one of several cities", condition: cityIn(`"Ankara","Izmir"`), person: person{city: "Izmir"}, want: true},
		{name: "none of several cities", condition: cityIn(`"Ankara","Izmir"`), person: person{city: "Istanbul"}, want: false},
		{name: "excluded city", condition: operator("city", "not_in", `,"cities":["Ankara","Izmir"]`), person: person{city: "Izmir"}, want: false},
		{name: "city that isn't excluded", condition: operator("city", "not_in", `,"cities":["Ankara","Izmir"]`), person: person{city: "Istanbul"}, want: true},

		// The signup counts as 00:00 UTC. That is exactly 30 days before midnight here.
		{name: "signup at the edge", condition: signedUpWithin30, person: person{signup: "2026-02-13"}, at: midnight, want: true},
		{name: "signup just outside", condition: signedUpWithin30, person: person{signup: "2026-02-13"}, at: midnight.Add(time.Second), want: false},
		{name: "signup just inside", condition: signedUpWithin30, person: person{signup: "2026-02-13"}, at: midnight.Add(-time.Second), want: true},
		{name: "signup today", condition: signedUpWithin30, person: person{signup: "2026-03-15"}, want: true},
		{name: "signup in the future", condition: signedUpWithin30, person: person{signup: "2026-03-16"}, want: false},
		{name: "old signup at the edge", condition: signedUpBefore30, person: person{signup: "2026-02-13"}, at: midnight, want: false},
		{name: "old signup just outside", condition: signedUpBefore30, person: person{signup: "2026-02-13"}, at: midnight.Add(time.Second), want: true},
		{name: "old signup just inside", condition: signedUpBefore30, person: person{signup: "2026-02-13"}, at: midnight.Add(-time.Second), want: false},
		{name: "old signup in the future", condition: signedUpBefore30, person: person{signup: "2026-03-16"}, want: false},

		{name: "cart at the edge", condition: cartWithin30, person: with(cart(ago(edge))), want: true},
		{name: "cart just outside", condition: cartWithin30, person: with(cart(ago(edge + time.Second))), want: false},
		{name: "cart just inside", condition: cartWithin30, person: with(cart(ago(edge - time.Second))), want: true},
		{name: "cart right now", condition: cartWithin30, person: with(cart(now)), want: true},
		{name: "old and recent cart", condition: cartWithin30, person: with(cart(ago(40*day)), cart(ago(day))), want: true},
		{name: "cart only in the future", condition: cartWithin30, person: with(cart(now.Add(time.Second))), want: false},
		{name: "old cart and one in the future", condition: cartWithin30, person: with(cart(ago(40*day)), cart(now.Add(time.Second))), want: false},
		{name: "recent cart and one in the future", condition: cartWithin30, person: with(cart(ago(day)), cart(now.Add(time.Second))), want: true},
		{name: "purchase instead of cart", condition: cartWithin30, person: with(purchase(ago(day))), want: false},
		{name: "cart without events", condition: cartWithin30, person: with(), want: false},

		{name: "purchase at the edge", condition: boughtWithin30, person: with(purchase(ago(edge))), want: true},
		{name: "purchase just outside", condition: boughtWithin30, person: with(purchase(ago(edge + time.Second))), want: false},
		{name: "purchase just inside", condition: boughtWithin30, person: with(purchase(ago(edge - time.Second))), want: true},
		{name: "purchase right now", condition: boughtWithin30, person: with(purchase(now)), want: true},
		{name: "old and recent purchase", condition: boughtWithin30, person: with(purchase(ago(40*day)), purchase(ago(day))), want: true},
		{name: "purchase only in the future", condition: boughtWithin30, person: with(purchase(now.Add(time.Second))), want: false},
		{name: "cart instead of purchase", condition: boughtWithin30, person: with(cart(ago(day))), want: false},
		{name: "purchase without events", condition: boughtWithin30, person: with(), want: false},

		{name: "no recent purchase at the edge", condition: notBoughtWithin30, person: with(purchase(ago(edge))), want: false},
		{name: "no recent purchase just outside", condition: notBoughtWithin30, person: with(purchase(ago(edge + time.Second))), want: true},
		{name: "no recent purchase just inside", condition: notBoughtWithin30, person: with(purchase(ago(edge - time.Second))), want: false},
		{name: "no recent purchase, but old and recent ones", condition: notBoughtWithin30, person: with(purchase(ago(40*day)), purchase(ago(day))), want: false},
		{name: "no recent purchase, one in the future", condition: notBoughtWithin30, person: with(purchase(now.Add(time.Second))), want: true},
		{name: "no recent purchase, recent and future ones", condition: notBoughtWithin30, person: with(purchase(ago(day)), purchase(now.Add(time.Second))), want: false},
		{name: "no recent purchase, only a cart", condition: notBoughtWithin30, person: with(cart(ago(day))), want: true},
		{name: "no recent purchase without events", condition: notBoughtWithin30, person: with(), want: true},

		{name: "never bought without events", condition: neverBought, person: with(), want: true},
		{name: "never bought, only a cart", condition: neverBought, person: with(cart(ago(day))), want: true},
		{name: "never bought, but long ago", condition: neverBought, person: with(purchase(ago(400 * day))), want: false},
		{name: "never bought, but right now", condition: neverBought, person: with(purchase(now)), want: false},
		{name: "never bought, one in the future", condition: neverBought, person: with(purchase(now.Add(time.Second))), want: true},

		{name: "left cart without events", condition: notBought, person: with(), want: false},
		{name: "left cart, only a purchase", condition: notBought, person: with(purchase(ago(day))), want: false},
		{name: "left cart", condition: notBought, person: with(cart(ago(day))), want: true},
		{name: "left cart, bought before", condition: notBought, person: with(purchase(ago(2*day)), cart(ago(day))), want: true},
		{name: "left cart, bought at the same moment", condition: notBought, person: with(cart(ago(day)), purchase(ago(day))), want: false},
		{name: "left cart, bought after", condition: notBought, person: with(cart(ago(2*day)), purchase(ago(day))), want: false},
		{name: "left cart, bought after an older one", condition: notBought, person: with(cart(ago(3*day)), purchase(ago(2*day)), cart(ago(day))), want: true},
		{name: "left cart, purchase in the future", condition: notBought, person: with(cart(ago(day)), purchase(now.Add(time.Second))), want: true},
		{name: "left cart only in the future", condition: notBought, person: with(cart(now.Add(time.Second))), want: false},
		{name: "bought after the cart, cart in the future", condition: notBought, person: with(cart(ago(2*day)), purchase(ago(day)), cart(now.Add(time.Second))), want: false},

		{name: "spent exactly the minimum", condition: spentAtLeast, person: with(paid("499.90", ago(day))), want: true},
		{name: "spent one kuruş too little", condition: spentAtLeast, person: with(paid("499.89", ago(day))), want: false},
		{name: "spent one kuruş more", condition: spentAtLeast, person: with(paid("499.91", ago(day))), want: true},
		{name: "spent the minimum in two purchases", condition: spentAtLeast, person: with(paid("200", ago(2*day)), paid("299.90", ago(day))), want: true},
		{name: "spent at the edge", condition: spentAtLeast, person: with(paid("499.90", ago(edge))), want: true},
		{name: "spent just outside", condition: spentAtLeast, person: with(paid("499.90", ago(edge+time.Second))), want: false},
		{name: "spent right now", condition: spentAtLeast, person: with(paid("499.90", now)), want: true},
		{name: "spent in the future", condition: spentAtLeast, person: with(paid("499.90", now.Add(time.Second))), want: false},
		{name: "expensive cart isn't spending", condition: spentAtLeast, person: with(event{"cart_add", ago(day), "9000"}), want: false},
		{name: "spent nothing", condition: spentAtLeast, person: with(), want: false},
		{name: "at least zero", condition: spent("0"), person: with(), want: true},

		{name: "spent exactly the maximum", condition: spentAtMost, person: with(paid("499.90", ago(day))), want: true},
		{name: "spent one kuruş too much", condition: spentAtMost, person: with(paid("499.91", ago(day))), want: false},
		{name: "spent too much in two purchases", condition: spentAtMost, person: with(paid("250", ago(2*day)), paid("250", ago(day))), want: false},
		{name: "spent too much at the edge", condition: spentAtMost, person: with(paid("9000", ago(edge))), want: false},
		{name: "spent too much just outside", condition: spentAtMost, person: with(paid("9000", ago(edge+time.Second))), want: true},
		{name: "spent too much in the future", condition: spentAtMost, person: with(paid("9000", now.Add(time.Second))), want: true},
		{name: "at most, without purchases", condition: spentAtMost, person: with(cart(ago(day))), want: true},
	}

	// The result must not depend on the time zone of the database session.
	for _, zone := range []string{"UTC", "Europe/Istanbul", "America/Los_Angeles"} {
		t.Run(zone, func(t *testing.T) {
			t.Parallel()

			conn := testdb.ConnectWithTables(t)
			if _, err := conn.Exec(t.Context(), "SELECT set_config('TimeZone', $1, false)", zone); err != nil {
				t.Fatalf("set time zone: %v", err)
			}
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					if tt.at.IsZero() {
						tt.at = now
					}
					want := 0
					if tt.want {
						want = 1
					}
					if got := countPeople(t, conn, rule(tt.condition), tt.at, tt.person); got != want {
						t.Errorf("%d people match %s, want %d", got, tt.condition, want)
					}
				})
			}
		})
	}
}

func TestCountNeedsEveryCondition(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	exampleBrief := rule(inIstanbul, recentCart, notBought)
	matching := with(purchase(ago(9*day)), cart(ago(2*day)))
	others := map[string]person{
		"another city":   {city: "Izmir", events: matching.events},
		"old cart":       with(cart(ago(40 * day))),
		"bought after":   with(cart(ago(2*day)), purchase(ago(day))),
		"nothing at all": with(),
	}

	if got := countPeople(t, conn, exampleBrief, now, matching); got != 1 {
		t.Errorf("%d people match, want the one who meets every condition", got)
	}
	everyone := []person{matching}
	for name, p := range others {
		if got := countPeople(t, conn, exampleBrief, now, p); got != 0 {
			t.Errorf("%s: %d people match, want 0", name, got)
		}
		everyone = append(everyone, p)
	}
	if got := countPeople(t, conn, exampleBrief, now, everyone...); got != 1 {
		t.Errorf("%d of all people match, want 1", got)
	}
}

// Each condition must get its own values, also when two of them have the same field.
func TestCountKeepsValuesApart(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	between7And30 := rule(
		operator("signup", "more_than_days_ago", `,"days":7`),
		operator("signup", "within_days", `,"days":30`),
		operator("total_spent", "at_least", `,"amount":100,"days":60`),
		operator("total_spent", "at_most", `,"amount":200,"days":10`),
	)
	// Signed up 15 days ago, spent 700 lira in 60 days, and 150 of them in the last 10.
	matching := person{signup: "2026-02-28", events: []event{paid("550", ago(20*day)), paid("150", ago(day))}}
	if got := countPeople(t, conn, between7And30, now, matching); got != 1 {
		t.Errorf("%d people match, want 1", got)
	}
	for name, p := range map[string]person{
		"signed up too recently": {signup: "2026-03-12", events: matching.events},
		"signed up too long ago": {signup: "2026-01-10", events: matching.events},
		"spent too little":       {signup: matching.signup, events: []event{paid("99", ago(day))}},
		"spent too much":         {signup: matching.signup, events: []event{paid("201", ago(day))}},
	} {
		if got := countPeople(t, conn, between7And30, now, p); got != 0 {
			t.Errorf("%s: %d people match, want 0", name, got)
		}
	}
}

func TestCountConditionsThatExcludeEachOther(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	never := operator("last_purchase", "never", "")
	recently := operator("last_purchase", "within_days", `,"days":30`)
	people := []person{with(), with(purchase(ago(day))), with(purchase(ago(40 * day)))}
	if got := countPeople(t, conn, rule(never, recently), now, people...); got != 0 {
		t.Errorf("%d people match, want 0", got)
	}
}

// Parse refuses such cities, because they aren't in our data. Here they are, so that only the
// parameters of the query stand between them and the database.
func TestCountNeverRunsValuesAsSQL(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	for _, city := range []string{
		`Istanbul') OR true --`,
		`Istanbul'; DELETE FROM users; --`,
		`' OR ''='`,
		`$1`,
		`{now}`,
	} {
		t.Run(city, func(t *testing.T) {
			quoted, err := json.Marshal(city)
			if err != nil {
				t.Fatalf("quote city: %v", err)
			}
			in, notIn := rule(cityIn(string(quoted))), rule(operator("city", "not_in", `,"cities":[`+string(quoted)+`]`))
			cities := append([]string{city}, knownCities...)
			resident, others := person{city: city}, []person{{city: "Istanbul"}, {city: "Izmir"}}

			for _, tt := range []struct {
				name, rule string
				people     []person
				want       int
			}{
				{"only the resident", in, []person{resident}, 1},
				{"nobody else", in, others, 0},
				{"not the resident", notIn, []person{resident}, 0},
				{"everybody else", notIn, others, 2},
			} {
				if got := countPeopleIn(t, conn, tt.rule, cities, now, tt.people...); got != tt.want {
					t.Errorf("%s: %d people match, want %d", tt.name, got, tt.want)
				}
			}
		})
	}
}

func TestCountReachablePeople(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	states := func(contact string) map[string]channel {
		return map[string]channel{
			"agreed":                    {agreed: true, contact: contact},
			"agreed, contact missing":   {agreed: true},
			"declined":                  {contact: contact},
			"declined, contact missing": {},
		}
	}
	var everyone []person
	for smsState, sms := range states("+900000000001") {
		for emailState, email := range states("test@example.com") {
			p := person{sms: sms, email: email}
			everyone = append(everyone, p)

			want := segment.Audience{Matching: 1}
			if smsState == "agreed" {
				want.Reachable, want.BySMS = 1, 1
			}
			if emailState == "agreed" {
				want.Reachable, want.ByEmail = 1, 1
			}
			if got := countAudience(t, conn, rule(inIstanbul), knownCities, now, p); got != want {
				t.Errorf("SMS %s, email %s: audience = %+v, want %+v", smsState, emailState, got, want)
			}
		}
	}

	// Reachable people who don't match the rule must not count.
	reachable := channel{agreed: true, contact: "contact"}
	everyone = append(everyone, person{city: "Izmir", sms: reachable, email: reachable})
	want := segment.Audience{Matching: 16, Reachable: 7, BySMS: 4, ByEmail: 4}
	if got := countAudience(t, conn, rule(inIstanbul), knownCities, now, everyone...); got != want {
		t.Errorf("all together: audience = %+v, want %+v", got, want)
	}
}

// Without conditions, a query would find everyone.
func TestCountRefusesEmptyRule(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	addPeople(t, conn, person{})
	if got, err := segment.Count(t.Context(), conn, segment.Rule{}, now); err == nil || got != (segment.Audience{}) {
		t.Errorf("Count = %+v, %v, want no audience and an error", got, err)
	}
}

func TestRecipients(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	if _, err := conn.Exec(t.Context(), `
		INSERT INTO users (id, first_name, last_name, city, signup_date, sms_consent, phone, email_consent, email) VALUES
			(1, 'Ada', 'A', 'Istanbul', '2025-01-01', true, '+900000000001', true, 'a@example.com'),
			(2, 'Ada', 'B', 'Istanbul', '2025-01-01', true, '+900000000002', false, 'b@example.com'),
			(3, 'Ada', 'C', 'Istanbul', '2025-01-01', true, NULL, false, NULL),
			(4, 'Ada', 'D', 'Izmir', '2025-01-01', false, '+900000000004', true, 'd@example.com'),
			(5, 'Can', 'E', 'Istanbul', '2025-01-01', false, '+900000000005', false, 'e@example.com'),
			(6, 'Can', 'F', 'Ankara', '2025-01-01', true, '+900000000006', true, 'f@example.com')`); err != nil {
		t.Fatalf("add people: %v", err)
	}
	r, err := segment.Parse([]byte(rule(`{"field":"city","operator":"in","cities":["Istanbul","Izmir"]}`)), knownCities)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got, err := segment.Recipients(t.Context(), conn, r, now)
	if err != nil {
		t.Fatalf("Recipients: %v", err)
	}
	// Neither Can can be here: one can't be reached, and the other lives in Ankara. Nobody has an address for a
	// channel that they didn't agree to.
	want := []segment.Recipient{
		{UserID: 1, FirstName: "Ada", City: "Istanbul", Phone: "+900000000001", Email: "a@example.com"},
		{UserID: 2, FirstName: "Ada", City: "Istanbul", Phone: "+900000000002"},
		{UserID: 4, FirstName: "Ada", City: "Izmir", Email: "d@example.com"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("recipients = %+v, want %+v", got, want)
	}
	groups := []segment.Group{
		{FirstName: "Ada", City: "Istanbul", BySMS: 2, ByEmail: 1},
		{FirstName: "Ada", City: "Izmir", ByEmail: 1},
	}
	if got := segment.Groups(got); !slices.Equal(got, groups) {
		t.Errorf("groups = %+v, want %+v", got, groups)
	}

	if got, err := segment.Recipients(t.Context(), conn, segment.Rule{}, now); err == nil || got != nil {
		t.Errorf("Recipients of an empty rule = %+v, %v, want nobody and an error", got, err)
	}
}

func TestCities(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	addPeople(t, conn, person{city: "Izmir"}, person{city: "Ankara"}, person{city: "Izmir"})
	got, err := segment.Cities(t.Context(), conn)
	if err != nil {
		t.Fatalf("Cities: %v", err)
	}
	if want := []string{"Ankara", "Izmir"}; !slices.Equal(got, want) {
		t.Errorf("cities = %q, want %q", got, want)
	}
}

// countPeople counts who matches among these people, and removes them again.
func countPeople(t *testing.T, conn *pgx.Conn, json string, at time.Time, people ...person) int {
	t.Helper()
	return countPeopleIn(t, conn, json, knownCities, at, people...)
}

func countPeopleIn(t *testing.T, conn *pgx.Conn, json string, cities []string, at time.Time, people ...person) int {
	t.Helper()
	return countAudience(t, conn, json, cities, at, people...).Matching
}

func countAudience(t *testing.T, conn *pgx.Conn, json string, cities []string, at time.Time, people ...person) segment.Audience {
	t.Helper()

	r, err := segment.Parse([]byte(json), cities)
	if err != nil {
		t.Fatalf("Parse(%s): %v", json, err)
	}
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(t.Context())
	addPeople(t, tx, people...)
	audience, err := segment.Count(t.Context(), tx, r, at)
	if err != nil {
		t.Fatalf("Count(%s): %v", json, err)
	}
	return audience
}

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func addPeople(t *testing.T, db execer, people ...person) {
	t.Helper()

	for i, p := range people {
		if p.city == "" {
			p.city = "Istanbul"
		}
		if p.signup == "" {
			p.signup = "2025-03-15"
		}
		if _, err := db.Exec(t.Context(), `
			INSERT INTO users (id, first_name, last_name, city, signup_date, sms_consent, phone, email_consent, email)
			VALUES ($1, 'Test', 'Person', $2, $3::text::date, $4, NULLIF($5, ''), $6, NULLIF($7, ''))`,
			i+1, p.city, p.signup, p.sms.agreed, p.sms.contact, p.email.agreed, p.email.contact); err != nil {
			t.Fatalf("add person %d: %v", i+1, err)
		}
		for _, e := range p.events {
			if _, err := db.Exec(t.Context(), `
				INSERT INTO shopping_events (user_id, kind, occurred_at, amount)
				VALUES ($1, $2, $3, $4::text::numeric)`, i+1, e.kind, e.at, e.amount); err != nil {
				t.Fatalf("add event for person %d: %v", i+1, err)
			}
		}
	}
}
