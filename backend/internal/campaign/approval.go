package campaign

import (
	"bytes"
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Approve saves one message for each recipient and channel, with its final text. Nothing is sent before Start.
//
// A person approves what is on their screen, so the version and the brief must be the ones that they see. If the
// recipients aren't the same people as before, the error is ErrRecipientsChanged. Only then, the other two values
// say what the marketer has to see and approve instead. Approving the same version again has no effect.
func Approve(ctx context.Context, db Database, id int64, version int32, brief string) (Campaign, content.Check, error) {
	var now Campaign
	var check content.Check
	changed := false
	err := change(ctx, db, id, func(ctx context.Context, tx pgx.Tx, saved saved) error {
		switch {
		case version != saved.version:
			return OldVersionError{saved.version}
		case brief != saved.brief:
			return ErrOtherBrief
		case saved.approved:
			return nil
		}
		list, err := findRecipients(ctx, tx, saved.brief, saved.audience, saved.audienceAt)
		if err != nil {
			return err
		}
		check = list.check(saved.draft)
		if !bytes.Equal(list.hash(), saved.recipients) {
			changed = true
			now = list.campaign(id, version+1)
			_, err := tx.Exec(ctx, "UPDATE campaigns SET version = $2, recipients = $3 WHERE id = $1", id, now.Version, list.hash())
			return err
		}
		if len(check.Problems) > 0 {
			return ErrNotReady
		}
		if err := saveMessages(ctx, tx, id, saved.draft, list); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE campaigns SET approved_at = now() WHERE id = $1", id)
		return err
	})
	if err == nil && changed {
		return now, check, ErrRecipientsChanged
	}
	return Campaign{}, content.Check{}, err
}

func saveMessages(ctx context.Context, tx pgx.Tx, id int64, draft content.Draft, list recipients) error {
	var rows [][]any
	for _, person := range list {
		text := draft.For(segment.Group{FirstName: person.FirstName, City: person.City})
		if person.Phone != "" {
			rows = append(rows, []any{id, person.UserID, "sms", person.Phone, nil, text.SMS})
		}
		if person.Email != "" {
			rows = append(rows, []any{id, person.UserID, "email", person.Email, text.Subject, text.Body})
		}
	}
	columns := []string{"campaign_id", "user_id", "channel", "address", "subject", "body"}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"messages"}, columns, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("save messages: %w", err)
	}
	return nil
}

// Cancel takes back the approval and deletes the messages. Without an approval, it has no effect.
func Cancel(ctx context.Context, db Database, id int64) error {
	return change(ctx, db, id, func(ctx context.Context, tx pgx.Tx, saved saved) error {
		if saved.started {
			return ErrStarted
		}
		return cancel(ctx, tx, id)
	})
}

func cancel(ctx context.Context, tx pgx.Tx, id int64) error {
	if _, err := tx.Exec(ctx, "DELETE FROM messages WHERE campaign_id = $1", id); err != nil {
		return fmt.Errorf("delete messages: %w", err)
	}
	if _, err := tx.Exec(ctx, "UPDATE campaigns SET approved_at = NULL WHERE id = $1", id); err != nil {
		return fmt.Errorf("cancel approval: %w", err)
	}
	return nil
}

// Start lets the workers send the messages of an approved campaign. From then on, nothing can change it. Starting it
// again has no effect.
func Start(ctx context.Context, db Database, id int64, version int32) error {
	return change(ctx, db, id, func(ctx context.Context, tx pgx.Tx, saved saved) error {
		switch {
		case version != saved.version:
			return OldVersionError{saved.version}
		case !saved.approved:
			return ErrNotApproved
		case saved.started:
			return nil
		}
		if _, err := tx.Exec(ctx, "UPDATE campaigns SET started_at = now() WHERE id = $1", id); err != nil {
			return fmt.Errorf("start campaign: %w", err)
		}
		if _, err := tx.Exec(ctx, "UPDATE messages SET next_attempt_at = now() WHERE campaign_id = $1", id); err != nil {
			return fmt.Errorf("release messages: %w", err)
		}
		return nil
	})
}
