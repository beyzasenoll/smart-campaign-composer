// Package segment checks the audience rules that the model writes.
package segment

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	maxDays = 365
	maxLira = 1_000_000_000
)

// Rule describes an audience. A person must meet all of its conditions. Only Parse can fill a Rule, so
// one with conditions has always been checked.
type Rule struct {
	conditions []condition
}

type condition struct {
	kind
	cities []string
	days   int
	kurus  int64 // 100 kuruş are one lira
}

// kind is what a condition asks about.
type kind struct {
	field    string
	operator string
}

// spec says which values a condition needs, and refuses all others. Its SQL finds the people who meet
// the condition. {cities}, {since}, {now} and {kurus} mark the places of the values, see audience.go.
type spec struct {
	cities, days, amount bool
	sql                  string
}

// supported lists every condition that a rule can contain. Consent and contact details must never be
// here: the audience query always checks them itself.
var supported = map[kind]spec{
	{"city", "in"}:                               {cities: true, sql: "u.city = ANY({cities})"},
	{"city", "not_in"}:                           {cities: true, sql: "u.city <> ALL({cities})"},
	{"signup", "within_days"}:                    {days: true, sql: signup + " BETWEEN {since} AND {now}"},
	{"signup", "more_than_days_ago"}:             {days: true, sql: signup + " < {since}"},
	{"last_cart_add", "within_days"}:             {days: true, sql: latestCart + " >= {since}"},
	{"last_purchase", "within_days"}:             {days: true, sql: latestPurchase + " >= {since}"},
	{"last_purchase", "not_within_days"}:         {days: true, sql: "coalesce(" + latestPurchase + " < {since}, true)"},
	{"last_purchase", "never"}:                   {sql: latestPurchase + " IS NULL"},
	{"last_purchase", "not_since_last_cart_add"}: {sql: latestCart + " > coalesce(" + latestPurchase + ", '-infinity')"},
	{"total_spent", "at_least"}:                  {days: true, amount: true, sql: spentKurus + " >= {kurus}"},
	{"total_spent", "at_most"}:                   {days: true, amount: true, sql: spentKurus + " <= {kurus}"},
}

// Parts of the SQL above. Events after {now} don't count, as if they hadn't happened.
const (
	// A signup has no time. Without UTC, the result would depend on the time zone of the session.
	signup = "u.signup_date::timestamp AT TIME ZONE 'UTC'"

	// These are NULL for people without such an event.
	latestCart     = "(SELECT max(occurred_at) FROM shopping_events WHERE user_id = u.id AND kind = 'cart_add' AND occurred_at <= {now})"
	latestPurchase = "(SELECT max(occurred_at) FROM shopping_events WHERE user_id = u.id AND kind = 'purchase' AND occurred_at <= {now})"

	spentKurus = "coalesce((SELECT sum(amount) * 100 FROM shopping_events WHERE user_id = u.id AND kind = 'purchase' AND occurred_at BETWEEN {since} AND {now}), 0)"
)

// Parse checks a rule in JSON. A rule can name only the given cities, in the same spelling. If any
// condition is invalid, Parse rejects the whole rule, because without that condition it would find more
// people. The error lists every problem, because the model gets only one more try.
func Parse(data []byte, cities []string) (Rule, error) {
	var input struct {
		Conditions []jsontext.Value `json:"conditions"`
	}
	if err := unmarshal(data, &input); err != nil {
		return Rule{}, fmt.Errorf("not a valid rule: %w", err)
	}
	if len(input.Conditions) == 0 {
		return Rule{}, errors.New("the rule has no conditions")
	}

	var rule Rule
	var problems []error
	for i, value := range input.Conditions {
		c, faults := parseCondition(value, cities)
		for _, fault := range faults {
			problems = append(problems, fmt.Errorf("condition %d: %w", i+1, fault))
		}
		rule.conditions = append(rule.conditions, c)
	}
	if len(problems) > 0 {
		return Rule{}, errors.Join(problems...)
	}
	return rule, nil
}

// parseCondition returns the condition, or everything that is wrong with it.
func parseCondition(data jsontext.Value, cities []string) (condition, []error) {
	// A pointer is nil when the value is missing or null.
	var input struct {
		Field    string          `json:"field"`
		Operator string          `json:"operator"`
		Cities   []string        `json:"cities"`
		Days     *int            `json:"days"`
		Amount   *jsontext.Value `json:"amount"`
	}
	if err := unmarshal(data, &input); err != nil {
		return condition{}, []error{err}
	}
	c := condition{kind: kind{input.Field, input.Operator}, cities: input.Cities}
	needs, ok := supported[c.kind]
	if !ok {
		return condition{}, []error{fmt.Errorf("field %q with operator %q is not supported", c.field, c.operator)}
	}

	var faults []error
	check := func(name string, needed, given bool) bool {
		switch {
		case needed && !given:
			faults = append(faults, fmt.Errorf("%s is missing", name))
		case given && !needed:
			faults = append(faults, fmt.Errorf("%s doesn't belong here", name))
		}
		return needed && given
	}
	if check("cities", needs.cities, input.Cities != nil) {
		if len(input.Cities) == 0 {
			faults = append(faults, errors.New("cities is empty"))
		}
		for _, city := range input.Cities {
			if !slices.Contains(cities, city) {
				faults = append(faults, fmt.Errorf("city %q is unknown", city))
			}
		}
	}
	if check("days", needs.days, input.Days != nil) {
		c.days = *input.Days
		if c.days < 1 || c.days > maxDays {
			faults = append(faults, fmt.Errorf("days must be from 1 to %d", maxDays))
		}
	}
	if check("amount", needs.amount, input.Amount != nil) {
		var err error
		if c.kurus, err = parseAmount(*input.Amount); err != nil {
			faults = append(faults, err)
		}
	}
	return c, faults
}

// parseAmount turns lira into kuruş. It works on the text, because a floating-point number can't hold
// an amount such as 499.90 exactly.
func parseAmount(value jsontext.Value) (int64, error) {
	lira, decimals, _ := strings.Cut(string(value), ".")
	if len(decimals) <= 2 {
		kurus, err := strconv.ParseInt(lira+(decimals + "00")[:2], 10, 64)
		if err == nil && kurus >= 0 && kurus <= maxLira*100 {
			return kurus, nil
		}
	}
	return 0, fmt.Errorf("amount must be a plain number from 0 to %d with at most two decimals", maxLira)
}

func unmarshal(data []byte, target any) error {
	return json.Unmarshal(data, target, json.RejectUnknownMembers(true))
}
