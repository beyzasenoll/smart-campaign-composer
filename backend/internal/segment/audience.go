package segment

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Audience says how many people a rule finds.
type Audience struct {
	Matching int
}

// Database is a connection, a pool or a transaction.
type Database interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Count finds the people who meet all conditions of the rule at the given time.
func Count(ctx context.Context, db Database, rule Rule, now time.Time) (Audience, error) {
	if len(rule.conditions) == 0 {
		return Audience{}, errors.New("count audience: the rule is empty")
	}
	where, args := buildWhere(rule, now)
	var a Audience
	if err := db.QueryRow(ctx, "SELECT count(*) FROM users u WHERE "+where, args...).Scan(&a.Matching); err != nil {
		return Audience{}, fmt.Errorf("count audience: %w", err)
	}
	return a, nil
}

// buildWhere joins the SQL of all conditions. The text consists only of our own SQL and numbered
// parameters such as $1. Every value goes into args, which PostgreSQL receives separately.
func buildWhere(rule Rule, now time.Time) (string, []any) {
	var parts []string
	var args []any
	for _, c := range rule.conditions {
		sql := supported[c.kind].sql
		for _, value := range []struct {
			place string
			value any
		}{
			{"{cities}", c.cities},
			{"{since}", now.Add(-time.Duration(c.days) * 24 * time.Hour)},
			{"{now}", now},
			{"{kurus}", c.kurus},
		} {
			// PostgreSQL refuses parameters that the query doesn't use.
			if strings.Contains(sql, value.place) {
				args = append(args, value.value)
				sql = strings.ReplaceAll(sql, value.place, "$"+strconv.Itoa(len(args)))
			}
		}
		parts = append(parts, sql)
	}
	return strings.Join(parts, " AND "), args
}

// Cities returns the cities in our data. A rule can name only these.
func Cities(ctx context.Context, db Database) ([]string, error) {
	rows, err := db.Query(ctx, "SELECT DISTINCT city FROM users ORDER BY city")
	if err != nil {
		return nil, fmt.Errorf("list cities: %w", err)
	}
	cities, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list cities: %w", err)
	}
	return cities, nil
}
