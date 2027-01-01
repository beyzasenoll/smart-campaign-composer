package evals

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Report is everything about one run. It is saved as JSON.
type Report struct {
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

// Recorder passes briefs on to the model and remembers what each request took.
type Recorder struct {
	Model segment.Model

	requests []Request
	price    price
}

// ProposeAudience implements segment.Model.
func (r *Recorder) ProposeAudience(ctx context.Context, request segment.Request) ([]byte, error) {
	r.requests = append(r.requests, Request{})
	current := &r.requests[len(r.requests)-1]
	if request.Rejected != nil {
		current.Correcting = request.Rejected.Reason
	}
	start := time.Now()
	answer, err := r.Model.ProposeAudience(ctx, request)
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
	if r.Error != "" {
		fmt.Fprintf(out, "           %s\n", r.Error)
	}
}

// printSummary prints what the user needs to decide whether to run more.
func (r Report) printSummary(out io.Writer) {
	grades := map[Grade]int{}
	var cost float64
	for _, result := range r.Results {
		grades[result.Grade]++
		for _, request := range result.Requests {
			if request.CostUSD != nil {
				cost += *request.CostUSD
			}
		}
	}
	fmt.Fprintf(out, "\n%d briefs: %d right, %d too broad, %d wrong.\n", len(r.Results), grades[Right], grades[TooBroad], grades[Wrong])
	if _, known := prices[r.Model]; !known {
		fmt.Fprintf(out, "The price of %s is unknown.\n", r.Model)
		return
	}
	const fullSet, runs = 28, 3 // see D-20 in DECISIONS.md
	fmt.Fprintf(out, "Cost of all answers: $%.4f. The full set, %d briefs run %d times each, would cost about $%.2f.\n",
		cost, fullSet, runs, cost/float64(len(r.Results))*fullSet*runs)
}
