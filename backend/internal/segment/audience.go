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

// Audience says how many people a rule finds, and how many of them we can reach. Someone is reachable
// on a channel if they agreed to it and we have their phone number or email address.
type Audience struct {
	Matching  int
	Reachable int // on at least one channel
	BySMS     int
	ByEmail   int
}

// Group is the people in an audience with the same first name and city, and how many of them we can reach on
// each channel. They all get the same text.
type Group struct {
	FirstName string
	City      string
	BySMS     int
	ByEmail   int
}

// Database is a connection, a pool or a transaction.
type Database interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// reachable says for each channel whether someone agreed to it and we know where to send the message.
const reachable = `u.sms_consent AND u.phone IS NOT NULL AS sms, u.email_consent AND u.email IS NOT NULL AS email`

// Count finds the people who meet all conditions of the rule at the given time.
func Count(ctx context.Context, db Database, rule Rule, now time.Time) (Audience, error) {
	if len(rule.conditions) == 0 && !rule.everyone {
		return Audience{}, errors.New("count audience: the rule is empty")
	}
	where, args := buildWhere(rule, now, nil)
	sql := `
		SELECT count(*),
		       count(*) FILTER (WHERE sms OR email),
		       count(*) FILTER (WHERE sms),
		       count(*) FILTER (WHERE email)
		FROM (SELECT ` + reachable + ` FROM users u WHERE ` + where + `) AS matching`
	var a Audience
	if err := db.QueryRow(ctx, sql, args...).Scan(&a.Matching, &a.Reachable, &a.BySMS, &a.ByEmail); err != nil {
		return Audience{}, fmt.Errorf("count audience: %w", err)
	}
	return a, nil
}

// Recipients returns the people in the audience who can be reached, in groups. The groups contain no contact
// details.
func Recipients(ctx context.Context, db Database, rule Rule, now time.Time) ([]Group, error) {
	if len(rule.conditions) == 0 && !rule.everyone {
		return nil, errors.New("list recipients: the rule is empty")
	}
	where, args := buildWhere(rule, now, nil)
	sql := `
		SELECT first_name, city, count(*) FILTER (WHERE sms), count(*) FILTER (WHERE email)
		FROM (SELECT u.first_name, u.city, ` + reachable + ` FROM users u WHERE ` + where + `) AS matching
		WHERE sms OR email
		GROUP BY first_name, city
		ORDER BY first_name, city`
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list recipients: %w", err)
	}
	groups, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Group, error) {
		var g Group
		err := row.Scan(&g.FirstName, &g.City, &g.BySMS, &g.ByEmail)
		return g, err
	})
	if err != nil {
		return nil, fmt.Errorf("list recipients: %w", err)
	}
	return groups, nil
}

// buildWhere joins the SQL of all conditions. The text consists only of our own SQL and numbered
// parameters such as $1. Every value goes into args, which PostgreSQL receives separately. The args can
// already contain the values of another part of the query.
func buildWhere(rule Rule, now time.Time, args []any) (string, []any) {
	if rule.everyone {
		return "true", args
	}
	var parts []string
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
