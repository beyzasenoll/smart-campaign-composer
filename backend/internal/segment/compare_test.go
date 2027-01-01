package segment_test

import (
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

func TestRuleEqual(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"same", ruleAnswer(inIstanbul, recentCart), ruleAnswer(inIstanbul, recentCart), true},
		{"other order of conditions", ruleAnswer(inIstanbul, recentCart), ruleAnswer(recentCart, inIstanbul), true},
		{"other order of cities", ruleAnswer(cityIn(`"Ankara","Izmir"`)), ruleAnswer(cityIn(`"Izmir","Ankara"`)), true},
		{"same amount written differently", ruleAnswer(spent("500")), ruleAnswer(spent("500.00")), true},
		{"everyone", everyone, everyone, true},

		{"one condition more", ruleAnswer(inIstanbul, recentCart), ruleAnswer(inIstanbul), false},
		{"other city", ruleAnswer(inIstanbul), ruleAnswer(cityIn(`"Ankara"`)), false},
		{"other operator", ruleAnswer(inIstanbul), ruleAnswer(operator("city", "not_in", `,"cities":["Istanbul"]`)), false},
		{"other days", ruleAnswer(cartWithin("30")), ruleAnswer(cartWithin("31")), false},
		{"other amount", ruleAnswer(spent("500")), ruleAnswer(spent("500.01")), false},
		{"everyone and a rule", everyone, ruleAnswer(inIstanbul), false},
		{"everyone and no rule", everyone, noAudience, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a, b := parsedRule(t, tt.a), parsedRule(t, tt.b)
			if a.Equal(b) != tt.want || b.Equal(a) != tt.want {
				t.Errorf("Equal = %v and %v, want %v", a.Equal(b), b.Equal(a), tt.want)
			}
		})
	}
}

func parsedRule(t *testing.T, answer string) segment.Rule {
	t.Helper()
	parsed, err := segment.ParseAnswer([]byte(answer), knownCities)
	if err != nil {
		t.Fatalf("ParseAnswer: %v", err)
	}
	return parsed.Rule
}
