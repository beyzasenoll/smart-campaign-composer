//go:build integration

package segment_test

import (
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

func TestFindsOthers(t *testing.T) {
	t.Parallel()

	conn := testdb.ConnectWithTables(t)
	addPeople(t, conn,
		with(cart(ago(time.Hour))),
		person{}, // has never done anything, so most conditions are neither true nor false in SQL
		person{city: "Ankara"},
	)
	tests := []struct {
		name           string
		rule, expected string
		want           bool
	}{
		{"same rule", ruleAnswer(inIstanbul), ruleAnswer(inIstanbul), false},
		{"fewer people", ruleAnswer(inIstanbul, recentCart), ruleAnswer(inIstanbul), false},
		{"someone without any cart", ruleAnswer(inIstanbul), ruleAnswer(inIstanbul, recentCart), true},
		{"other people", ruleAnswer(cityIn(`"Ankara"`)), ruleAnswer(inIstanbul), true},
		{"everyone", everyone, ruleAnswer(inIstanbul), true},
		{"everyone expected", ruleAnswer(inIstanbul), everyone, false},
		{"nobody", ruleAnswer(cityIn(`"Izmir"`)), ruleAnswer(inIstanbul), false},
		// Both rules have values, which must not be mixed up.
		{"longer period", ruleAnswer(cartWithin("30")), ruleAnswer(cartWithin("1")), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := segment.FindsOthers(t.Context(), conn, parsedRule(t, tt.rule), parsedRule(t, tt.expected), now)
			if err != nil || got != tt.want {
				t.Errorf("FindsOthers = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}
