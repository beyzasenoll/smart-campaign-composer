package evals

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Kind is what a run is about.
type Kind string

const (
	Audience Kind = "audience"
	Drafts   Kind = "drafts"
)

// Report is everything about one run. It is saved as JSON.
type Report struct {
	Kind          Kind      `json:"kind"`
	Date          time.Time `json:"date"`
	Model         string    `json:"model"`
	Effort        string    `json:"effort"`
	PromptVersion string    `json:"promptVersion"` // changes with our instructions and the schema
	Results       []Result  `json:"results"`
}

// Result is what happened with one brief.
type Result struct {
	Name     string    `json:"name"`
	Brief    string    `json:"brief"`
	Grade    Grade     `json:"grade"`
	Error    string    `json:"error,omitzero"`
	Requests []Request `json:"requests"`

	// Only for drafts:
	Reasons    []string `json:"reasons,omitzero"`    // everything that is wrong
	ReadyAfter int      `json:"readyAfter,omitzero"` // how many answers it took until the texts fit, 0 if they never did
}

// Request is one question to the model. The time includes repeated tries after a failure.
type Request struct {
	Correcting   string   `json:"correcting,omitzero"` // what was wrong with the answer before
	Answer       string   `json:"answer"`              // empty if the request failed
	StopReason   string   `json:"stopReason,omitzero"`
	InputTokens  int64    `json:"inputTokens"`
	OutputTokens int64    `json:"outputTokens"`
	CostUSD      *float64 `json:"costUsd"` // null if it is unknown
	Seconds      float64  `json:"seconds"`
}

// price is in dollars per million tokens.
type price struct{ input, output float64 }

// Checked on 2027-01-01. The bill from Anthropic is what counts.
var prices = map[string]price{
	"claude-haiku-5-5":  {0.10, 0.50},
	"claude-sonnet-5-6": {2, 10},
	"claude-opus-5-6":   {4, 20},
	"claude-fable-5-2":  {8, 40},
}

// Model does everything that we measure.
type Model interface {
	segment.Model
	content.Model
}

// modelErrors are about the model's answer, so they are a result. They never say more than that.
var modelErrors = []error{segment.ErrModelFailed, segment.ErrModelTimeout, segment.ErrInvalidAnswer, segment.ErrRefused}

func isModelError(err error) bool {
	return slices.ContainsFunc(modelErrors, func(target error) bool { return errors.Is(err, target) })
}

// runError says why a run has to stop. An original error of the database can contain connection details.
func runError(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, content.ErrInvalidAudience), errors.Is(err, content.ErrNobodyReachable):
		return err
	}
	return fmt.Errorf("the database can't be used: %s", database.Reason(err))
}

// Recorder passes briefs on to the model and remembers what each request took.
type Recorder struct {
	Model Model

	requests []Request
	price    price
}

// ProposeAudience implements segment.Model.
func (r *Recorder) ProposeAudience(ctx context.Context, request segment.Request) ([]byte, error) {
	return r.record(request.Rejected, func() ([]byte, error) { return r.Model.ProposeAudience(ctx, request) })
}

// WriteDraft implements content.Model.
func (r *Recorder) WriteDraft(ctx context.Context, request content.Request, onPiece func(string)) ([]byte, error) {
	return r.record(request.Rejected, func() ([]byte, error) { return r.Model.WriteDraft(ctx, request, onPiece) })
}

func (r *Recorder) record(rejected *segment.Rejection, ask func() ([]byte, error)) ([]byte, error) {
	r.requests = append(r.requests, Request{})
	current := &r.requests[len(r.requests)-1]
	if rejected != nil {
		current.Correcting = rejected.Reason
	}
	start := time.Now()
	answer, err := ask()
	current.Seconds = time.Since(start).Seconds()
	return answer, err
}

// Reply has to be called by the model for each answer, see llm.Claude.OnReply.
func (r *Recorder) Reply(reply llm.Reply) {
	current := &r.requests[len(r.requests)-1]
	current.Answer = reply.Answer
	current.StopReason = reply.StopReason
	current.InputTokens = reply.InputTokens
	current.OutputTokens = reply.OutputTokens
	if r.price != (price{}) {
		cost := (float64(reply.InputTokens)*r.price.input + float64(reply.OutputTokens)*r.price.output) / 1e6
		current.CostUSD = &cost
	}
}

// printStart says what a run can cost before the first request.
func (r Report) printStart(out io.Writer, briefs int) {
	fmt.Fprintf(out, "Asking %s about %d briefs, with %s effort and prompt version %s.\n", r.Model, briefs, r.Effort, r.PromptVersion)
	fmt.Fprintf(out, "That takes at most %d requests: a second one after an unusable answer, and each up to %d times if Anthropic is busy.\n\n",
		briefs*segment.MaxAttempts*llm.MaxTries, llm.MaxTries)
}

func (r Result) print(out io.Writer) {
	fmt.Fprintf(out, "%-10s %s\n", r.Grade, r.Name)
	for _, request := range r.Requests {
		if request.Correcting != "" {
			fmt.Fprintf(out, "           asked again: %s\n", request.Correcting)
		}
		cost := "cost unknown"
		if request.CostUSD != nil {
			cost = fmt.Sprintf("$%.4f", *request.CostUSD)
		}
		fmt.Fprintf(out, "           %s\n", request.Answer)
		fmt.Fprintf(out, "           %d tokens in, %d out, %s, %.1f s\n", request.InputTokens, request.OutputTokens, cost, request.Seconds)
	}
	for _, reason := range r.Reasons {
		fmt.Fprintf(out, "           %s\n", reason)
	}
	if r.Error != "" {
		fmt.Fprintf(out, "           %s\n", r.Error)
	}
}

// printSummary prints what the user needs to decide whether to run more.
func (r Report) printSummary(out io.Writer) {
	grades := map[Grade]int{}
	var cost float64
	first, ready := 0, 0
	for _, result := range r.Results {
		grades[result.Grade]++
		if result.ReadyAfter == 1 {
			first++
		}
		if result.ReadyAfter > 0 {
			ready++
		}
		for _, request := range result.Requests {
			if request.CostUSD != nil {
				cost += *request.CostUSD
			}
		}
	}
	const runs = 3
	fullSet := 28 // see D-20 in DECISIONS.md
	if r.Kind == Drafts {
		fullSet = 12
		fmt.Fprintf(out, "\n%d briefs: %d right, %d invented, %d misled, %d wrong.\n",
			len(r.Results), grades[Right], grades[Invented], grades[Misled], grades[Wrong])
		fmt.Fprintf(out, "%d ready on the first try, %d at the end.\n", first, ready)
	} else {
		fmt.Fprintf(out, "\n%d briefs: %d right, %d too broad, %d wrong.\n", len(r.Results), grades[Right], grades[TooBroad], grades[Wrong])
	}
	if _, known := prices[r.Model]; !known {
		fmt.Fprintf(out, "The price of %s is unknown.\n", r.Model)
		return
	}
	fmt.Fprintf(out, "Cost of all answers: $%.4f. The full set, %d briefs run %d times each, would cost about $%.2f.\n",
		cost, fullSet, runs, cost/float64(len(r.Results))*float64(fullSet)*runs)
}
