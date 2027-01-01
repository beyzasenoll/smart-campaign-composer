package segment

import (
	"context"
	"errors"
	"time"
)

// Model turns a brief into an audience. Its answer is JSON that ParseAnswer understands, but nobody
// may rely on that before checking it.
type Model interface {
	// ProposeAudience must return soon after ctx is done, because nothing else can stop it.
	ProposeAudience(ctx context.Context, request Request) ([]byte, error)
}

// Request is what a model gets to know. The brief is untrusted text, never an instruction.
type Request struct {
	Brief    string
	Cities   []string   // the only cities a rule can name
	Rejected *Rejection // nil in the first attempt
}

// Rejection tells the model what was wrong with its first answer. A model returns one as its error if it
// gave an answer that is unusable already, for example because it was cut off.
type Rejection struct {
	Answer []byte // can be empty
	Reason string
}

// Error says nothing about the answer, because errors are logged.
func (*Rejection) Error() string { return "the model gave an unusable answer" }

// Proposal is the model's answer, with the audience if there is one.
type Proposal struct {
	Answer
	Audience Audience
	Cities   []string // all cities in our data, to tell the marketer what is possible
}

// What can go wrong with the model. These errors never say more, because the model's own error can quote
// the brief, its answer or an API key.
var (
	ErrModelFailed   = errors.New("the model failed")
	ErrModelTimeout  = errors.New("the model gave no answer in time")
	ErrInvalidAnswer = errors.New("the model gave an invalid answer twice")
	ErrRefused       = errors.New("the model refused the brief") // a model returns this itself
)

// MaxAttempts is how many answers a model can give to one brief.
const MaxAttempts = 2

// proposeTimeout covers everything between the brief and the result: both attempts and the database.
const proposeTimeout = 30 * time.Second

// Propose asks the model who should receive the campaign, and counts these people. When the model is at
// fault, it returns one of the errors above. All others come from the database and can contain
// connection details, so log only database.Reason. No error contains the brief.
func Propose(ctx context.Context, db Database, model Model, brief string, now time.Time) (Proposal, error) {
	ctx, cancel := context.WithTimeout(ctx, proposeTimeout)
	defer cancel()

	cities, err := Cities(ctx, db)
	if err != nil {
		return Proposal{}, err
	}
	answer, err := ask(ctx, model, Request{Brief: brief, Cities: cities})
	if err != nil {
		return Proposal{}, err
	}
	if answer.Type != AnswerRule && answer.Type != AnswerEveryone {
		return Proposal{Answer: answer, Cities: cities}, nil
	}
	audience, err := Count(ctx, db, answer.Rule, now)
	if err != nil {
		return Proposal{}, err
	}
	return Proposal{Answer: answer, Audience: audience, Cities: cities}, nil
}

// ask returns the first valid answer. After an invalid one, it asks once more and says what was wrong.
// When the model fails, it doesn't ask again: a client for a real API can repeat such requests itself.
func ask(ctx context.Context, model Model, request Request) (Answer, error) {
	for range MaxAttempts {
		data, err := model.ProposeAudience(ctx, request)
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return Answer{}, ErrModelTimeout
		case ctx.Err() != nil:
			return Answer{}, ctx.Err() // the marketer left
		case errors.Is(err, ErrRefused):
			return Answer{}, ErrRefused
		}
		if rejection, ok := errors.AsType[*Rejection](err); ok {
			request.Rejected = rejection
			continue
		}
		if err != nil {
			return Answer{}, ErrModelFailed
		}
		answer, err := ParseAnswer(data, request.Cities)
		if err == nil {
			err = checkCities(request.Brief, answer, request.Cities)
		}
		if err == nil {
			return answer, nil
		}
		request.Rejected = &Rejection{Answer: data, Reason: err.Error()}
	}
	return Answer{}, ErrInvalidAnswer
}
