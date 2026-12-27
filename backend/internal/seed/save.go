package seed

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Fill saves the users and events for the given day, unless the database already has users. It
// reports whether it saved them. It saves everything or nothing, because the next run would take
// half of the data for a finished job. Two calls at the same time can't create duplicates, but one of
// them fails, so setup runs only one at a time.
func Fill(ctx context.Context, conn *pgx.Conn, day time.Time) (bool, error) {
	var hasUsers bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users)").Scan(&hasUsers); err != nil {
		return false, fmt.Errorf("look for existing users: %w", err)
	}
	if hasUsers {
		return false, nil
	}

	users, events := Generate(day)
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := copyUsers(ctx, tx, users); err != nil {
			return fmt.Errorf("save users: %w", err)
		}
		if err := copyEvents(ctx, tx, events); err != nil {
			return fmt.Errorf("save shopping events: %w", err)
		}
		return nil
	})
	return err == nil, err
}

func copyUsers(ctx context.Context, tx pgx.Tx, users []User) error {
	columns := []string{"id", "first_name", "last_name", "email", "phone", "city", "signup_date", "sms_consent", "email_consent"}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"users"}, columns,
		pgx.CopyFromSlice(len(users), func(i int) ([]any, error) {
			u := users[i]
			return []any{u.ID, u.FirstName, u.LastName, orNull(u.Email), orNull(u.Phone), u.City, u.SignupDate, u.SMSConsent, u.EmailConsent}, nil
		}))
	return err
}

func copyEvents(ctx context.Context, tx pgx.Tx, events []Event) error {
	columns := []string{"user_id", "kind", "occurred_at", "amount"}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"shopping_events"}, columns,
		pgx.CopyFromSlice(len(events), func(i int) ([]any, error) {
			e := events[i]
			lira := pgtype.Numeric{Int: big.NewInt(e.Kurus), Exp: -2, Valid: true}
			return []any{e.UserID, e.Kind, e.OccurredAt, lira}, nil
		}))
	return err
}

// orNull turns empty text into NULL, so that queries for missing contact details find these users.
func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}
