package segment

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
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

// Recipient is someone in an audience whom we can reach. Phone and Email are empty if we can't or mustn't use them.
type Recipient struct {
	UserID    int64
	FirstName string
	City      string
	Phone     string
	Email     string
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

// Whether someone agreed to a channel and we know where to send the message.
const (
	bySMS   = `(u.sms_consent AND u.phone IS NOT NULL)`
	byEmail = `(u.email_consent AND u.email IS NOT NULL)`
)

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
		FROM (SELECT ` + bySMS + ` AS sms, ` + byEmail + ` AS email FROM users u WHERE ` + where + `) AS matching`
	var a Audience
	if err := db.QueryRow(ctx, sql, args...).Scan(&a.Matching, &a.Reachable, &a.BySMS, &a.ByEmail); err != nil {
		return Audience{}, fmt.Errorf("count audience: %w", err)
	}
	return a, nil
}

// Recipients returns the people in the audience who can be reached, in the order of their IDs.
func Recipients(ctx context.Context, db Database, rule Rule, now time.Time) ([]Recipient, error) {
	if len(rule.conditions) == 0 && !rule.everyone {
		return nil, errors.New("list recipients: the rule is empty")
	}
	where, args := buildWhere(rule, now, nil)
	sql := `
		SELECT id, first_name, city, CASE WHEN sms THEN phone ELSE '' END, CASE WHEN email_ok THEN email ELSE '' END
		FROM (SELECT u.id, u.first_name, u.city, u.phone, u.email, ` + bySMS + ` AS sms, ` + byEmail + ` AS email_ok
		      FROM users u WHERE ` + where + `) AS matching
		WHERE sms OR email_ok
		ORDER BY id`
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list recipients: %w", err)
	}
	people, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Recipient, error) {
		var r Recipient
		err := row.Scan(&r.UserID, &r.FirstName, &r.City, &r.Phone, &r.Email)
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("list recipients: %w", err)
	}
	return people, nil
}

// Groups puts people with the same first name and city together. The groups contain no contact details.
func Groups(people []Recipient) []Group {
	type key struct{ firstName, city string }
	groups := map[key]Group{}
	for _, r := range people {
		k := key{r.FirstName, r.City}
		g := groups[k]
		g.FirstName, g.City = r.FirstName, r.City
		if r.Phone != "" {
			g.BySMS++
		}
		if r.Email != "" {
			g.ByEmail++
		}
		groups[k] = g
	}
	return slices.SortedFunc(maps.Values(groups), func(a, b Group) int {
		return cmp.Or(strings.Compare(a.FirstName, b.FirstName), strings.Compare(a.City, b.City))
	})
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
