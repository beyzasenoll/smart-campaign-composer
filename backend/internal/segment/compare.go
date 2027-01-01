package segment

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// Equal reports whether both rules have the same conditions. The order doesn't matter.
func (r Rule) Equal(other Rule) bool {
	return r.everyone == other.everyone && slices.Equal(r.sorted(), other.sorted())
}

func (r Rule) sorted() []string {
	var conditions []string
	for _, c := range r.conditions {
		cities := slices.Sorted(slices.Values(c.cities))
		conditions = append(conditions, fmt.Sprintf("%s %s %q %d %d", c.field, c.operator, cities, c.days, c.kurus))
	}
	slices.Sort(conditions)
	return conditions
}

// FindsOthers reports whether the rule finds anybody whom the expected rule doesn't find. The evals use it
// to recognize an audience that is too broad.
func FindsOthers(ctx context.Context, db Database, rule, expected Rule, now time.Time) (bool, error) {
	found, args := buildWhere(rule, now, nil)
	wanted, args := buildWhere(expected, now, args)
	// IS NOT TRUE, because a condition is NULL for people who never added anything to their cart.
	sql := "SELECT EXISTS (SELECT FROM users u WHERE (" + found + ") AND (" + wanted + ") IS NOT TRUE)"
	var others bool
	if err := db.QueryRow(ctx, sql, args...).Scan(&others); err != nil {
		return false, fmt.Errorf("compare audiences: %w", err)
	}
	return others, nil
}
