// Package seed creates the fake customers and their shopping history.
package seed

import (
	"fmt"
	"math/rand/v2"
	"time"
)

const (
	userCount     = 5000
	istanbulShare = 0.30
	smsShare      = 0.60
	emailShare    = 0.70

	noEmailShare = 0.05
	noPhoneShare = 0.05

	// How people shop. Everyone else has events on random days.
	inactiveShare      = 0.10 // no events
	abandonedCartShare = 0.15 // a recent cart addition and no purchase after it
	boughtSoonShare    = 0.10 // a recent cart addition and a purchase soon after it

	recentDays  = 30
	historyDays = 365
	signupDays  = 3 * 365
)

// User is a fake customer.
type User struct {
	ID           int64
	FirstName    string
	LastName     string
	Email        string // empty when missing
	Phone        string // empty when missing
	City         string
	SignupDate   time.Time
	SMSConsent   bool
	EmailConsent bool
}

// Kinds of shopping events.
const (
	CartAdd  = "cart_add"
	Purchase = "purchase"
)

// Event is one cart addition or purchase.
type Event struct {
	UserID     int64
	Kind       string
	OccurredAt time.Time
	Kurus      int64 // 100 kuruş are one lira
}

// Generate returns the users and events for the given day in UTC. The last events are from the day
// before.
func Generate(day time.Time) ([]User, []Event) {
	g := &generator{
		rand:  rand.New(rand.NewPCG(1, 1)), // a fixed seed, so the people are always the same
		today: day.UTC().Truncate(24 * time.Hour),
	}
	for id := range int64(userCount) {
		g.addUser(id + 1)
	}
	return g.users, g.events
}

type generator struct {
	rand   *rand.Rand
	today  time.Time
	users  []User
	events []Event
}

func (g *generator) addUser(id int64) {
	signedUp := g.between(1, signupDays)
	user := User{
		ID:           id,
		FirstName:    g.pick(firstNames),
		LastName:     g.pick(lastNames),
		City:         g.city(),
		SignupDate:   g.today.AddDate(0, 0, -signedUp),
		SMSConsent:   g.chance(smsShare),
		EmailConsent: g.chance(emailShare),
	}
	// Nobody can receive a message at these addresses. See D-10 in DECISIONS.md before changing them.
	if !g.chance(noEmailShare) {
		user.Email = fmt.Sprintf("customer-%04d@example.com", id)
	}
	if !g.chance(noPhoneShare) {
		user.Phone = fmt.Sprintf("+90000%07d", id)
	}
	g.users = append(g.users, user)

	// Nobody shops before signing up.
	oldest := min(signedUp, historyDays)
	switch group := g.rand.Float64(); {
	case group < inactiveShare:
	case group < inactiveShare+abandonedCartShare:
		g.addRecentCart(id, oldest)
	case group < inactiveShare+abandonedCartShare+boughtSoonShare:
		cart := g.addRecentCart(id, oldest)
		wait := min(3*24*time.Hour, g.today.Sub(cart))
		g.addEvent(id, Purchase, cart.Add(time.Minute+g.below(wait-time.Minute)))
	default:
		for range g.between(1, 15) {
			kind := CartAdd
			if g.chance(0.4) {
				kind = Purchase
			}
			g.addEvent(id, kind, g.timeOn(g.between(1, oldest)))
		}
	}
}

// addRecentCart adds a recent cart addition and up to four older events. It returns the time of the
// recent one. Half of the people have never bought anything before it.
func (g *generator) addRecentCart(id int64, oldest int) time.Time {
	daysAgo := g.between(1, min(recentDays, oldest))
	hasBought := g.chance(0.5)
	if daysAgo < oldest {
		for range g.between(0, 4) {
			kind := CartAdd
			if hasBought && g.chance(0.5) {
				kind = Purchase
			}
			g.addEvent(id, kind, g.timeOn(g.between(daysAgo+1, oldest)))
		}
	}
	cart := g.timeOn(daysAgo)
	g.addEvent(id, CartAdd, cart)
	return cart
}

func (g *generator) addEvent(id int64, kind string, at time.Time) {
	g.events = append(g.events, Event{
		UserID:     id,
		Kind:       kind,
		OccurredAt: at.Truncate(time.Second),
		Kurus:      int64(g.between(5_000, 200_000)),
	})
}

// timeOn returns a time on the day that many days ago. It leaves the last hour free, so another event
// can follow before the day ends.
func (g *generator) timeOn(daysAgo int) time.Time {
	return g.today.AddDate(0, 0, -daysAgo).Add(g.below(23 * time.Hour))
}

func (g *generator) below(limit time.Duration) time.Duration {
	return time.Duration(g.rand.Int64N(int64(limit)))
}

func (g *generator) city() string {
	if g.chance(istanbulShare) {
		return "Istanbul"
	}
	return g.pick(otherCities)
}

func (g *generator) pick(from []string) string { return from[g.rand.IntN(len(from))] }

func (g *generator) chance(share float64) bool { return g.rand.Float64() < share }

// between returns a number from low to high, including both.
func (g *generator) between(low, high int) int { return low + g.rand.IntN(high-low+1) }
