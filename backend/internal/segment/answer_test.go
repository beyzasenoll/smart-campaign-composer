package segment_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

const (
	everyone   = `{"answer":"everyone"}`
	noAudience = `{"answer":"no_audience"}`
)

func TestParseAnswerAccepts(t *testing.T) {
	t.Parallel()

	exampleBrief, err := segment.Parse([]byte(rule(inIstanbul, recentCart, notBought)), knownCities)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	tests := []struct {
		name   string
		answer string
		want   segment.Answer
	}{
		{"rule", ruleAnswer(inIstanbul, recentCart, notBought), segment.Answer{Type: segment.AnswerRule, Rule: exampleBrief}},
		{"one unsupported part", cannotFilterBy(`"women over 40"`),
			segment.Answer{Type: segment.AnswerUnsupported, Unsupported: []string{"women over 40"}}},
		{"two unsupported parts", cannotFilterBy(`"women","over 40"`),
			segment.Answer{Type: segment.AnswerUnsupported, Unsupported: []string{"women", "over 40"}}},
		{"no audience", noAudience, segment.Answer{Type: segment.AnswerNoAudience}},
		{"rule and another city", withOtherCities(ruleAnswer(inIstanbul, recentCart, notBought), `"Ankara","Izmir"`),
			segment.Answer{Type: segment.AnswerRule, Rule: exampleBrief, OtherCities: []string{"Ankara", "Izmir"}}},
		{"null counts as not given", `{"answer":"no_audience","rule":null,"parts":null,"other_cities":null}`, segment.Answer{Type: segment.AnswerNoAudience}},
		{"no other cities", withOtherCities(noAudience, ``), segment.Answer{Type: segment.AnswerNoAudience}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := segment.ParseAnswer([]byte(tt.answer), knownCities)
			if err != nil {
				t.Fatalf("ParseAnswer: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("answer = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// Everyone is an audience of its own. An empty rule must never mean the same.
func TestParseAnswerEveryone(t *testing.T) {
	t.Parallel()

	got, err := segment.ParseAnswer([]byte(everyone), knownCities)
	if err != nil {
		t.Fatalf("ParseAnswer: %v", err)
	}
	if got.Type != segment.AnswerEveryone || reflect.DeepEqual(got.Rule, segment.Rule{}) {
		t.Errorf("answer = %+v, want everyone, with a rule that isn't empty", got)
	}
}

func TestParseAnswerRejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		answer string
		want   string
	}{
		{"empty text", ``, "not a valid answer"},
		{"null", `null`, `answer "" is unknown`},
		{"list", `[` + everyone + `]`, "not a valid answer"},
		{"text before", `Sure! ` + everyone, "not a valid answer"},
		{"text after", everyone + ` Done.`, "not a valid answer"},
		{"two answers", everyone + noAudience, "not a valid answer"},
		{"SQL", `SELECT * FROM users`, "not a valid answer"},
		{"no type", `{}`, `answer "" is unknown`},
		{"rule without its type", rule(inIstanbul), `"conditions"`},
		{"unknown type", `{"answer":"all"}`, `answer "all" is unknown`},
		{"capital letter", `{"answer":"Everyone"}`, `answer "Everyone" is unknown`},
		{"type isn't text", `{"answer":true}`, "not a valid answer"},
		{"type twice", `{"answer":"no_audience","answer":"everyone"}`, "duplicate"},
		{"unknown key", `{"answer":"everyone","reason":"The brief says so."}`, `"reason"`},

		{"rule missing", `{"answer":"rule"}`, "rule is missing"},
		{"rule null", `{"answer":"rule","rule":null}`, "rule is missing"},
		{"empty rule", ruleAnswer(), "no conditions"},
		{"invalid rule", ruleAnswer(inIstanbul, cartWithin("366")), "condition 2: days must be from 1 to 365"},
		{"unknown city", ruleAnswer(cityIn(`"Trabzon"`)), `city "Trabzon" is unknown`},
		{"rule with parts", `{"answer":"rule","rule":` + rule(inIstanbul) + `,"parts":["women"]}`, "parts doesn't belong here"},

		{"everyone with a rule", `{"answer":"everyone","rule":` + rule(inIstanbul) + `}`, "rule doesn't belong here"},
		{"everyone with parts", `{"answer":"everyone","parts":["women"]}`, "parts doesn't belong here"},
		{"no audience with a rule", `{"answer":"no_audience","rule":` + rule(inIstanbul) + `}`, "rule doesn't belong here"},
		{"no audience with parts", `{"answer":"no_audience","parts":["women"]}`, "parts doesn't belong here"},

		{"parts missing", `{"answer":"unsupported"}`, "parts is missing"},
		{"parts empty", cannotFilterBy(``), "parts is empty"},
		{"empty part", cannotFilterBy(`"women",""`), "part 2 is blank"},
		{"blank part", cannotFilterBy(`" \n"`), "part 1 is blank"},
		{"parts as text", `{"answer":"unsupported","parts":"women"}`, "not a valid answer"},

		{"unknown other city", withOtherCities(everyone, `"Trabzon"`), `other_cities: city "Trabzon" is unknown`},
		{"other city twice", withOtherCities(everyone, `"Ankara","Ankara"`), `other_cities: city "Ankara" is listed twice`},
		{"other city in a condition", withOtherCities(ruleAnswer(recentCart, inIstanbul), `"Istanbul"`), `city "Istanbul" is in a condition too`},
		{"other city that is excluded", withOtherCities(ruleAnswer(operator("city", "not_in", `,"cities":["Ankara"]`)), `"Ankara"`), `city "Ankara" is in a condition too`},
		{"other cities as text", `{"answer":"everyone","other_cities":"Ankara"}`, "not a valid answer"},
		{"no audience with another city", withOtherCities(noAudience, `"Ankara"`), "other_cities doesn't belong here"},
		{"unsupported with another city", withOtherCities(cannotFilterBy(`"women"`), `"Ankara"`), "other_cities doesn't belong here"},

		{"unsupported with a rule", `{"answer":"unsupported","parts":["women"],"rule":` + rule(inIstanbul) + `}`, "rule doesn't belong here"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := segment.ParseAnswer([]byte(tt.answer), knownCities)
			if err == nil {
				t.Fatalf("ParseAnswer(%s) accepted the answer", tt.answer)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to contain %q", err, tt.want)
			}
			if !reflect.DeepEqual(got, segment.Answer{}) {
				t.Errorf("answer = %+v with the error, want an empty one", got)
			}
		})
	}
}

func ruleAnswer(conditions ...string) string {
	return `{"answer":"rule","rule":` + rule(conditions...) + `}`
}

// withOtherCities adds cities that aren't about the audience to an answer.
func withOtherCities(answer, cities string) string {
	return strings.TrimSuffix(answer, "}") + `,"other_cities":[` + cities + `]}`
}

func cannotFilterBy(parts string) string {
	return `{"answer":"unsupported","parts":[` + parts + `]}`
}
