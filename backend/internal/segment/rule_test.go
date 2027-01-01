package segment_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

var knownCities = []string{"Ankara", "Istanbul", "Izmir"}

const (
	inIstanbul  = `{"field":"city","operator":"in","cities":["Istanbul"]}`
	recentCart  = `{"field":"last_cart_add","operator":"within_days","days":30}`
	notBought   = `{"field":"last_purchase","operator":"not_since_last_cart_add"}`
	unsupported = `{"field":"sms_consent","operator":"in"}`
)

func TestParseAccepts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		rule string
	}{
		{"city in", rule(inIstanbul)},
		{"city not in", rule(`{"field":"city","operator":"not_in","cities":["Istanbul"]}`)},
		{"signup within", rule(`{"field":"signup","operator":"within_days","days":30}`)},
		{"signup before", rule(`{"field":"signup","operator":"more_than_days_ago","days":30}`)},
		{"cart within", rule(recentCart)},
		{"purchase within", rule(`{"field":"last_purchase","operator":"within_days","days":30}`)},
		{"purchase not within", rule(`{"field":"last_purchase","operator":"not_within_days","days":30}`)},
		{"never bought", rule(`{"field":"last_purchase","operator":"never"}`)},
		{"not bought since cart", rule(notBought)},
		{"spent at least", rule(`{"field":"total_spent","operator":"at_least","amount":500,"days":30}`)},
		{"spent at most", rule(`{"field":"total_spent","operator":"at_most","amount":500,"days":30}`)},
		{"example brief", rule(inIstanbul, recentCart, notBought)},
		{"one day", rule(cartWithin("1"))},
		{"365 days", rule(cartWithin("365"))},
		{"several cities", rule(`{"field":"city","operator":"in","cities":["Istanbul","Izmir"]}`)},
		{"spent nothing", rule(spent("0"))},
		{"one decimal", rule(spent("499.9"))},
		{"two decimals", rule(spent("499.90"))},
		{"largest amount", rule(spent("1000000000"))},
		{"largest amount with decimals", rule(spent("1000000000.00"))},
		{"null counts as not given", rule(`{"field":"last_purchase","operator":"never","cities":null,"days":null,"amount":null}`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checkAccepted(t, tt.rule)
		})
	}
}

func TestDescribe(t *testing.T) {
	t.Parallel()

	tests := []struct {
		condition string
		want      string
	}{
		{inIstanbul, "live in Istanbul"},
		{cityIn(`"Istanbul","Ankara","Izmir"`), "live in Istanbul, Ankara or Izmir"},
		{`{"field":"city","operator":"not_in","cities":["Istanbul","Ankara"]}`, "don't live in Istanbul or Ankara"},
		{`{"field":"signup","operator":"within_days","days":30}`, "signed up in the last 30 days"},
		{`{"field":"signup","operator":"more_than_days_ago","days":1}`, "signed up more than 1 day ago"},
		{recentCart, "added something to their cart in the last 30 days"},
		{cartWithin("1"), "added something to their cart in the last 1 day"},
		{`{"field":"last_purchase","operator":"within_days","days":30}`, "bought something in the last 30 days"},
		{`{"field":"last_purchase","operator":"not_within_days","days":30}`, "haven't bought anything in the last 30 days"},
		{`{"field":"last_purchase","operator":"never"}`, "have never bought anything"},
		{notBought, "haven't bought anything since they last added something to their cart"},
		{spent("499.9"), "spent at least 499.90 lira in the last 30 days"},
		{`{"field":"total_spent","operator":"at_most","amount":500,"days":30}`, "spent at most 500 lira in the last 30 days"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			r, err := segment.Parse([]byte(rule(tt.condition)), knownCities)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got := r.Describe(); !slices.Equal(got, []string{tt.want}) {
				t.Errorf("description = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseRejectsForm(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		rule string
		want string
	}{
		// Not only JSON
		{"empty text", ``, "not a valid rule"},
		{"null", `null`, "no conditions"},
		{"broken", `{"conditions":[`, "not a valid rule"},
		{"list instead of object", `[` + inIstanbul + `]`, "not a valid rule"},
		{"text before", `Sure! ` + rule(inIstanbul), "not a valid rule"},
		{"text after", rule(inIstanbul) + ` Done.`, "not a valid rule"},
		{"second object", rule(inIstanbul) + rule(notBought), "not a valid rule"},

		// No conditions
		{"conditions missing", `{}`, "no conditions"},
		{"conditions null", `{"conditions":null}`, "no conditions"},
		{"conditions empty", rule(), "no conditions"},
		{"condition null", rule(`null`), "condition 1"},

		// Unknown keys
		{"SQL next to the conditions", `{"conditions":[` + inIstanbul + `],"sql":"SELECT 1"}`, `"sql"`},
		{"or in a condition", rule(`{"field":"last_purchase","operator":"never","or":[]}`), `"or"`},
		{"capital letter", rule(`{"Field":"last_purchase","operator":"never"}`), `"Field"`},
		{"same key twice", rule(`{"field":"last_purchase","field":"city","operator":"never"}`), "duplicate"},
		{"conditions twice", `{"conditions":[` + inIstanbul + `],"conditions":[` + notBought + `]}`, "duplicate"},

		// Unknown fields and operators
		{"first name", rule(`{"field":"first_name","operator":"in"}`), `"first_name"`},
		{"last name", rule(`{"field":"last_name","operator":"in"}`), `"last_name"`},
		{"email", rule(`{"field":"email","operator":"in"}`), `"email"`},
		{"phone", rule(`{"field":"phone","operator":"in"}`), `"phone"`},
		{"SMS consent", rule(unsupported), `"sms_consent"`},
		{"email consent", rule(`{"field":"email_consent","operator":"in"}`), `"email_consent"`},
		{"unknown operator", rule(`{"field":"city","operator":"like","cities":["Istanbul"]}`), `"like"`},
		{"operator of another field", rule(`{"field":"city","operator":"never"}`), `"never"`},
		{"cart never", rule(`{"field":"last_cart_add","operator":"never"}`), `"never"`},
		{"field missing", rule(`{"operator":"never"}`), "not supported"},
		{"operator missing", rule(`{"field":"last_purchase"}`), "not supported"},

		// Values
		{"cities missing", rule(`{"field":"city","operator":"in"}`), "cities is missing"},
		{"cities empty", rule(`{"field":"city","operator":"in","cities":[]}`), "cities is empty"},
		{"days missing", rule(`{"field":"last_cart_add","operator":"within_days"}`), "days is missing"},
		{"days null", rule(`{"field":"last_cart_add","operator":"within_days","days":null}`), "days is missing"},
		{"amount missing", rule(`{"field":"total_spent","operator":"at_least","days":30}`), "amount is missing"},
		{"days of the amount missing", rule(`{"field":"total_spent","operator":"at_least","amount":500}`), "days is missing"},
		{"days not needed", rule(`{"field":"last_purchase","operator":"never","days":30}`), "days doesn't belong"},
		{"cities not needed", rule(`{"field":"last_purchase","operator":"never","cities":["Istanbul"]}`), "cities doesn't belong"},
		{"amount not needed", rule(`{"field":"last_cart_add","operator":"within_days","days":30,"amount":5}`), "amount doesn't belong"},
		{"days as text", rule(`{"field":"last_cart_add","operator":"within_days","days":"30"}`), "days"},
		{"half a day", rule(`{"field":"last_cart_add","operator":"within_days","days":30.5}`), "days"},
		{"cities as text", rule(`{"field":"city","operator":"in","cities":"Istanbul"}`), "cities"},
		{"amount as text", rule(`{"field":"total_spent","operator":"at_least","amount":"500","days":30}`), "amount"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checkRejected(t, tt.rule, tt.want)
		})
	}
}

func TestParseRejectsValues(t *testing.T) {
	t.Parallel()

	const (
		wrongDays   = "days must be from 1 to 365"
		wrongAmount = "amount must be a plain number from 0 to 1000000000 with at most two decimals"
	)
	tests := []struct {
		name string
		rule string
		want string
	}{
		{"no days", rule(cartWithin("0")), wrongDays},
		{"negative days", rule(cartWithin("-1")), wrongDays},
		{"366 days", rule(cartWithin("366")), wrongDays},
		{"days too large for Go", rule(cartWithin("99999999999999999999")), "days"},
		{"days of the amount", rule(`{"field":"total_spent","operator":"at_most","amount":500,"days":366}`), wrongDays},

		{"unknown city", rule(cityIn(`"Trabzon"`)), `"Trabzon"`},
		{"known and unknown city", rule(cityIn(`"Istanbul","Trabzon"`)), `"Trabzon"`},
		{"unknown city in not_in", rule(`{"field":"city","operator":"not_in","cities":["Trabzon"]}`), `"Trabzon"`},
		{"SQL as a city", rule(cityIn(`"Istanbul') OR true --"`)), `"Istanbul') OR true --"`},
		{"lower case city", rule(cityIn(`"istanbul"`)), `"istanbul"`},
		{"empty city", rule(cityIn(`""`)), `""`},

		{"negative amount", rule(spent("-1")), wrongAmount},
		{"slightly negative amount", rule(spent("-0.01")), wrongAmount},
		{"three decimals", rule(spent("10.999")), wrongAmount},
		{"one kuruş too much", rule(spent("1000000000.01")), wrongAmount},
		{"ten kuruş too much", rule(spent("1000000000.1")), wrongAmount},
		{"one lira too much", rule(spent("1000000001")), wrongAmount},
		{"amount too large for Go", rule(spent("99999999999999999999")), wrongAmount},
		{"exponent", rule(spent("5e2")), wrongAmount},
		{"exponent after a decimal", rule(spent("1.5e2")), wrongAmount},
		{"huge exponent", rule(spent("1e400")), wrongAmount},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checkRejected(t, tt.rule, tt.want, "condition 1: ")
		})
	}
}

// The model gets one more try, so it has to learn everything that is wrong, and where.
func TestParseNamesEveryProblemOfACondition(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		condition string
		want      string
	}{
		{"wrong values", `{"field":"last_cart_add","operator":"within_days","cities":["Istanbul"]}`,
			"condition 2: cities doesn't belong here\ncondition 2: days is missing"},
		{"unknown cities", cityIn(`"Trabzon","Istanbul","Paris"`),
			"condition 2: city \"Trabzon\" is unknown\ncondition 2: city \"Paris\" is unknown"},
		{"different checks", `{"field":"total_spent","operator":"at_most","amount":-1,"days":0}`,
			"condition 2: days must be from 1 to 365\ncondition 2: amount must be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checkRejected(t, rule(inIstanbul, tt.condition), tt.want)
		})
	}
}

// One invalid condition must never leave a rule with the others, because that would find more people.
func TestParseRejectsWholeRule(t *testing.T) {
	t.Parallel()

	for place := range 3 {
		for _, tt := range []struct{ name, invalid, want string }{
			{"unknown field", unsupported, `"sms_consent"`},
			{"366 days", cartWithin("366"), "days must be"},
		} {
			t.Run(fmt.Sprintf("%s in condition %d", tt.name, place+1), func(t *testing.T) {
				t.Parallel()

				conditions := []string{inIstanbul, recentCart, notBought}
				conditions[place] = tt.invalid
				checkRejected(t, rule(conditions...), fmt.Sprintf("condition %d: ", place+1), tt.want)
			})
		}
	}
}

func TestParseNamesEveryInvalidCondition(t *testing.T) {
	t.Parallel()

	_, err := segment.Parse([]byte(rule(unsupported, recentCart, cartWithin("366"))), knownCities)
	if err == nil {
		t.Fatal("Parse accepted the rule")
	}
	for _, want := range []string{`condition 1: `, `"sms_consent"`, `condition 3: `, `days must be`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to contain %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "condition 2") {
		t.Errorf("error = %q, but condition 2 is valid", err)
	}
}

func rule(conditions ...string) string {
	return `{"conditions":[` + strings.Join(conditions, ",") + `]}`
}

func operator(field, name, values string) string {
	return `{"field":"` + field + `","operator":"` + name + `"` + values + `}`
}

func cityIn(cities string) string {
	return `{"field":"city","operator":"in","cities":[` + cities + `]}`
}

func cartWithin(days string) string {
	return `{"field":"last_cart_add","operator":"within_days","days":` + days + `}`
}

func spent(amount string) string {
	return `{"field":"total_spent","operator":"at_least","amount":` + amount + `,"days":30}`
}

func checkAccepted(t *testing.T, json string) {
	t.Helper()
	got, err := segment.Parse([]byte(json), knownCities)
	if err != nil {
		t.Fatalf("Parse(%s): %v", json, err)
	}
	if reflect.DeepEqual(got, segment.Rule{}) {
		t.Errorf("Parse(%s) returned an empty rule", json)
	}
}

func checkRejected(t *testing.T, json string, wants ...string) {
	t.Helper()
	got, err := segment.Parse([]byte(json), knownCities)
	if err == nil {
		t.Fatalf("Parse(%s) accepted the rule", json)
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%s): error = %q, want it to contain %q", json, err, want)
		}
	}
	if !reflect.DeepEqual(got, segment.Rule{}) {
		t.Errorf("Parse(%s) returned %+v with the error, want an empty rule", json, got)
	}
}
