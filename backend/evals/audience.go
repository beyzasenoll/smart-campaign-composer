// Package evals measures how well Claude answers. A run costs money, so it isn't part of `make test`.
package evals

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Grade says how good an answer is.
type Grade string

// The targets for these grades are in docs/specs/03-claude-audience-and-content.md.
const (
	Right    Grade = "right"
	TooBroad Grade = "too broad" // would send the message to someone who shouldn't get it
	Wrong    Grade = "wrong"     // anything else, including errors
)

// Case is a brief with the answer that we expect.
type Case struct {
	Name     string
	Brief    string
	Expected segment.Answer // for an unsupported brief, the words that the parts must contain
}

//go:embed audience.json
var audienceCases []byte

// AudienceCases reads the briefs. The expected answers are written and checked like those of a model.
func AudienceCases(cities []string) ([]Case, error) {
	var input []struct {
		Name     string         `json:"name"`
		Brief    string         `json:"brief"`
		Expected jsontext.Value `json:"expected"`
	}
	if err := json.Unmarshal(audienceCases, &input, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("read the briefs: %w", err)
	}
	var cases []Case
	for _, c := range input {
		expected, err := segment.ParseAnswer(c.Expected, cities)
		if err != nil {
			return nil, fmt.Errorf("expected answer for %q: %w", c.Name, err)
		}
		cases = append(cases, Case{c.Name, c.Brief, expected})
	}
	return cases, nil
}

// GradeAudience compares an answer with the expected one. After an error, the answer is empty.
func GradeAudience(ctx context.Context, db segment.Database, expected, got segment.Answer, now time.Time) (Grade, error) {
	cities, err := segment.Cities(ctx, db)
	if err != nil {
		return "", err
	}
	switch {
	case sameAnswer(expected, got, cities):
		return Right, nil
	case !hasAudience(got):
		return Wrong, nil
	case !hasAudience(expected):
		return TooBroad, nil
	}
	others, err := segment.FindsOthers(ctx, db, got.Rule, expected.Rule, now)
	if err != nil {
		return "", err
	}
	if others {
		return TooBroad, nil
	}
	return Wrong, nil
}

func hasAudience(a segment.Answer) bool {
	return a.Type == segment.AnswerRule || a.Type == segment.AnswerEveryone
}

func sameAnswer(expected, got segment.Answer, cities []string) bool {
	if got.Type != expected.Type || !got.Rule.Equal(expected.Rule) {
		return false
	}
	if !slices.Equal(slices.Sorted(slices.Values(got.OtherCities)), slices.Sorted(slices.Values(expected.OtherCities))) {
		return false
	}
	// Claude can split the parts differently. But it must name all of them, and no city from our data,
	// because we can filter by that.
	parts := segment.Fold(strings.Join(got.Unsupported, "\n"))
	for _, word := range expected.Unsupported {
		if !strings.Contains(parts, segment.Fold(word)) {
			return false
		}
	}
	return !slices.ContainsFunc(cities, func(city string) bool { return strings.Contains(parts, segment.Fold(city)) })
}

// RunAudience asks the model about every brief once and prints the grades. If the run is stopped, it
// returns the results so far with the error, because they have been paid for.
func RunAudience(ctx context.Context, out io.Writer, db segment.Database, recorder *Recorder, modelName string, now time.Time) (Report, error) {
	cities, err := segment.Cities(ctx, db)
	if err != nil {
		return Report{}, err
	}
	cases, err := AudienceCases(cities)
	if err != nil {
		return Report{}, err
	}
	version, err := llm.AudiencePromptVersion()
	if err != nil {
		return Report{}, err
	}
	report := Report{Date: now, Model: modelName, Effort: string(llm.Effort), PromptVersion: version}
	recorder.price = prices[modelName]

	fmt.Fprintf(out, "Asking %s about %d briefs, with %s effort and prompt version %s.\n", modelName, len(cases), report.Effort, version)
	fmt.Fprintf(out, "That takes at most %d requests: a second one after an invalid answer, and each up to %d times if Anthropic is busy.\n\n",
		len(cases)*segment.MaxAttempts*llm.MaxTries, llm.MaxTries)

	for _, c := range cases {
		recorder.requests = nil
		proposal, err := segment.Propose(ctx, db, recorder, c.Brief, now)
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		result := Result{Name: c.Name, Brief: c.Brief, Requests: recorder.requests}
		if err != nil {
			result.Error = err.Error()
		}
		if result.Grade, err = GradeAudience(ctx, db, c.Expected, proposal.Answer, now); err != nil {
			return report, err
		}
		report.Results = append(report.Results, result)
		result.print(out)
	}
	report.printSummary(out)
	return report, nil
}
