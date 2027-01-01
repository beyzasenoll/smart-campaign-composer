// Package campaign saves campaigns and lets a person approve and start them.
package campaign

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Database is a connection or a pool.
type Database interface {
	segment.Database
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Campaign is the state that the marketer sees. An approval is only for this version and these numbers.
type Campaign struct {
	ID      int64 `json:"id"`
	Version int32 `json:"version"`
	BySMS   int   `json:"bySms"` // how many messages would be sent
	ByEmail int   `json:"byEmail"`
}

// Reasons why a request has no effect.
var (
	ErrUnknown           = errors.New("there is no such campaign")
	ErrOldVersion        = errors.New("the campaign has another version")
	ErrStarted           = errors.New("the campaign has been started")
	ErrOtherBrief        = errors.New("the texts were written for another brief")
	ErrNotReady          = errors.New("the draft isn't ready")
	ErrRecipientsChanged = errors.New("the recipients have changed")
	ErrNotApproved       = errors.New("the campaign isn't approved")
)

// OldVersionError is the ErrOldVersion that says which version is saved, so that the page can save a newer one.
type OldVersionError struct{ Saved int32 }

func (e OldVersionError) Error() string {
	return fmt.Sprintf("%v: %d", ErrOldVersion, e.Saved)
}

// Is makes it count as ErrOldVersion.
func (e OldVersionError) Is(target error) bool { return target == ErrOldVersion }

// timeout is short, because the marketer waits, and only the database can be slow.
const timeout = 10 * time.Second

// Save saves a new campaign with a draft that a model has just written, and checks the draft. The audience is the
// JSON of a segment.Answer to the brief. Its periods always end at the given time, so the list of recipients
// doesn't change while the marketer is working.
//
// Errors are content.ErrInvalidAudience, content.ErrNobodyReachable or one from the database, which can contain
// connection details.
func Save(ctx context.Context, db Database, brief string, audience []byte, draft content.Draft, now time.Time) (Campaign, content.Check, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	now = now.Truncate(time.Microsecond) // PostgreSQL saves no more than that
	list, err := findRecipients(ctx, db, brief, audience, now)
	if err != nil {
		return Campaign{}, content.Check{}, err
	}
	c := list.campaign(0, 1)
	if err := db.QueryRow(ctx, `
		INSERT INTO campaigns (brief, audience, audience_at, sms, subject, body, recipients)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		brief, audience, now, draft.SMS, draft.Subject, draft.Body, list.hash()).Scan(&c.ID); err != nil {
		return Campaign{}, content.Check{}, fmt.Errorf("save campaign: %w", err)
	}
	return c, list.check(draft), nil
}

// Edit saves a changed draft, whether it is ready or not, and checks it. It cancels the approval, because that was
// for other texts. The page numbers its versions, so an edit that arrives late can't replace a newer one.
//
// If nobody can be reached anymore, the draft is saved too, and the error is content.ErrNobodyReachable. Other
// errors are those above, and one from the database.
func Edit(ctx context.Context, db Database, id int64, version int32, draft content.Draft) (Campaign, content.Check, error) {
	var c Campaign
	var check content.Check
	err := change(ctx, db, id, func(ctx context.Context, tx pgx.Tx, saved saved) error {
		switch {
		case saved.started:
			return ErrStarted
		case version <= saved.version:
			return OldVersionError{saved.version}
		}
		list, err := findRecipients(ctx, tx, saved.brief, saved.audience, saved.audienceAt)
		if err != nil && !errors.Is(err, content.ErrNobodyReachable) {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaigns SET sms = $2, subject = $3, body = $4, version = $5, recipients = $6 WHERE id = $1`,
			id, draft.SMS, draft.Subject, draft.Body, version, list.hash()); err != nil {
			return fmt.Errorf("save draft: %w", err)
		}
		if err := cancel(ctx, tx, id); err != nil {
			return err
		}
		c, check = list.campaign(id, version), list.check(draft)
		return nil
	})
	if err == nil && c.BySMS+c.ByEmail == 0 {
		err = content.ErrNobodyReachable
	}
	if err != nil {
		return Campaign{}, content.Check{}, err
	}
	return c, check, nil
}

// saved is what the database has about a campaign.
type saved struct {
	brief      string
	audience   []byte
	audienceAt time.Time
	draft      content.Draft
	version    int32
	recipients []byte
	approved   bool
	started    bool
}

// change runs a function that changes a campaign. Everything in it happens, or nothing. While it runs, all other
// changes to this campaign wait, so that two of them can't both rely on the same state.
func change(ctx context.Context, db Database, id int64, do func(context.Context, pgx.Tx, saved) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var s saved
		err := tx.QueryRow(ctx, `
			SELECT brief, audience, audience_at, sms, subject, body, version, recipients, approved_at IS NOT NULL, started_at IS NOT NULL
			FROM campaigns WHERE id = $1 FOR UPDATE`, id).
			Scan(&s.brief, &s.audience, &s.audienceAt, &s.draft.SMS, &s.draft.Subject, &s.draft.Body, &s.version, &s.recipients, &s.approved, &s.started)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknown
		}
		if err != nil {
			return fmt.Errorf("load campaign: %w", err)
		}
		return do(ctx, tx, s)
	})
}

// recipients is who gets the messages of a campaign.
type recipients []segment.Recipient

func findRecipients(ctx context.Context, db segment.Database, brief string, audience []byte, now time.Time) (recipients, error) {
	return content.Recipients(ctx, db, brief, audience, now)
}

func (r recipients) campaign(id int64, version int32) Campaign {
	c := Campaign{ID: id, Version: version}
	for _, person := range r {
		if person.Phone != "" {
			c.BySMS++
		}
		if person.Email != "" {
			c.ByEmail++
		}
	}
	return c
}

func (r recipients) check(draft content.Draft) content.Check {
	return content.CheckDraft(draft, segment.Groups(r))
}

// hash is the same only for the same people on the same channels. The numbers alone could hide that one person has
// replaced another.
func (r recipients) hash() []byte {
	h := sha256.New()
	for _, person := range r {
		fmt.Fprintln(h, person.UserID, person.Phone != "", person.Email != "")
	}
	return h.Sum(nil)
}
