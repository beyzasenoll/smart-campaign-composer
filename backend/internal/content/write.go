package content

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Model writes the texts of a campaign. Its answer is JSON that ParseDraft understands, but nobody may rely
// on that before checking it.
type Model interface {
	// WriteDraft passes on each piece of its answer as soon as it has it, and returns the whole answer at the
	// end. It must return soon after ctx is done, because nothing else can stop it. If it refuses the brief or
	// its answer is unusable, it returns the errors that segment.Model returns.
	WriteDraft(ctx context.Context, request Request, onPiece func(string)) ([]byte, error)
}

// Request is what a model gets to know. The brief is untrusted text, never an instruction.
type Request struct {
	Brief    string
	Rejected *segment.Rejection // nil in the first attempt
}

// Watcher learns what happens before the draft is complete.
type Watcher interface {
	// Text is the next piece of one of the texts. Nobody has checked it yet.
	Text(part Part, piece string)
	// Correcting means that the draft has to be written again, so all pieces so far are void.
	Correcting()
}

// Errors that aren't the model's fault.
var (
	ErrInvalidAudience = errors.New("the audience isn't valid")
	ErrNobodyReachable = errors.New("nobody in the audience can be reached")
)

const (
	// writeTimeout covers everything between the request and the checked draft: both attempts and the database.
	writeTimeout = 60 * time.Second

	// recheckTimeout is short, because the marketer waits for every change, and only the database can be slow.
	recheckTimeout = 10 * time.Second
)

// Write asks the model for a draft for the audience, and checks it. The audience is the JSON of a
// segment.Answer. It comes from the page, so it is checked like the answer of a model. The draft can have
// problems, which are in its Check.
//
// Errors are the ones above, or those of segment.Propose: when the model is at fault, one of its four errors,
// and otherwise one from the database that can contain connection details. No error contains the brief or a
// text.
func Write(ctx context.Context, db segment.Database, model Model, brief string, audience []byte, now time.Time, watcher Watcher) (Draft, Check, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	people, err := recipients(ctx, db, brief, audience, now)
	if err != nil {
		return Draft{}, Check{}, err
	}
	return ask(ctx, model, Request{Brief: brief}, people, watcher)
}

// Recheck checks a draft after the marketer has changed it, like Write does. It asks no model.
func Recheck(ctx context.Context, db segment.Database, brief string, audience []byte, draft Draft, now time.Time) (Check, error) {
	ctx, cancel := context.WithTimeout(ctx, recheckTimeout)
	defer cancel()

	people, err := recipients(ctx, db, brief, audience, now)
	if err != nil {
		return Check{}, err
	}
	return CheckDraft(draft, people), nil
}

// recipients returns who can be reached in an audience from the page.
func recipients(ctx context.Context, db segment.Database, brief string, audience []byte, now time.Time) ([]segment.Group, error) {
	cities, err := segment.Cities(ctx, db)
	if err != nil {
		return nil, err
	}
	answer, err := segment.CheckAnswer(audience, brief, cities)
	if err != nil || answer.Type != segment.AnswerRule && answer.Type != segment.AnswerEveryone {
		return nil, ErrInvalidAudience
	}
	people, err := segment.Recipients(ctx, db, answer.Rule, now)
	if err != nil {
		return nil, err
	}
	if len(people) == 0 {
		return nil, ErrNobodyReachable
	}
	return people, nil
}

// ask returns the first draft without problems. If the last one has problems too, it returns that one, because
// the marketer can correct it. When the model fails, it doesn't ask again.
func ask(ctx context.Context, model Model, request Request, recipients []segment.Group, watcher Watcher) (Draft, Check, error) {
	var draft Draft
	var check Check
	err := segment.ErrInvalidAnswer // until there is a draft
	for attempt := range segment.MaxAttempts {
		if attempt > 0 {
			watcher.Correcting()
		}
		var soFar unfinished
		data, failure := model.WriteDraft(ctx, request, func(piece string) { soFar.add(piece, watcher.Text) })
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return Draft{}, Check{}, segment.ErrModelTimeout
		case ctx.Err() != nil:
			return Draft{}, Check{}, ctx.Err() // the marketer left
		case errors.Is(failure, segment.ErrRefused):
			return Draft{}, Check{}, segment.ErrRefused
		}
		if rejection, ok := errors.AsType[*segment.Rejection](failure); ok {
			request.Rejected = rejection
			continue
		}
		if failure != nil {
			return Draft{}, Check{}, segment.ErrModelFailed
		}
		next, invalid := ParseDraft(data)
		if invalid != nil {
			request.Rejected = &segment.Rejection{Answer: data, Reason: invalid.Error()}
			continue
		}
		draft, check, err = next, CheckDraft(next, recipients), nil
		if len(check.Problems) == 0 {
			break
		}
		var reasons []string
		for _, problem := range check.Problems {
			reasons = append(reasons, problem.String())
		}
		request.Rejected = &segment.Rejection{Answer: data, Reason: strings.Join(reasons, "\n")}
	}
	return draft, check, err
}
