//go:build integration

package evals_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/beyzasenoll/smart-campaign-composer/backend/evals"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/seed"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

var now = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

const (
	inIstanbul = `{"field":"city","operator":"in","cities":["Istanbul"]}`
	cart30     = `{"field":"last_cart_add","operator":"within_days","days":30}`
	cart60     = `{"field":"last_cart_add","operator":"within_days","days":60}`
	notSince   = `{"field":"last_purchase","operator":"not_since_last_cart_add"}`
	never      = `{"field":"last_purchase","operator":"never"}`
	everyone   = `{"answer":"everyone"}`
	noAudience = `{"answer":"no_audience"}`
	example    = `{"answer":"rule","rule":{"conditions":[` + inIstanbul + `,` + cart30 + `,` + notSince + `]}}`
)

func TestGradeAudience(t *testing.T) {
	t.Parallel()

	conn, cities := connectWithFakeData(t)
	tests := []struct {
		name          string
		expected, got string // got is empty after an error
		want          evals.Grade
	}{
		{"same rule", example, example, evals.Right},
		{"same rule in another order", example, `{"answer":"rule","rule":{"conditions":[` + notSince + `,` + cart30 + `,` + inIstanbul + `]}}`, evals.Right},
		{"everyone", everyone, everyone, evals.Right},
		{"no audience", noAudience, noAudience, evals.Right},
		{"unsupported, in other words", unsupported("women", "40"), unsupported("women", "over 40 years"), evals.Right},
		{"unsupported, in one part", unsupported("women", "40"), unsupported("Women over 40"), evals.Right},
		{"other cities in another order", otherCities("Ankara", "Izmir"), otherCities("Izmir", "Ankara"), evals.Right},

		{"condition missing", example, `{"answer":"rule","rule":{"conditions":[` + inIstanbul + `,` + cart30 + `]}}`, evals.TooBroad},
		{"longer period", example, `{"answer":"rule","rule":{"conditions":[` + inIstanbul + `,` + cart60 + `,` + notSince + `]}}`, evals.TooBroad},
		{"everyone instead of a rule", example, everyone, evals.TooBroad},
		{"everyone instead of unsupported", unsupported("women"), everyone, evals.TooBroad},
		{"rule instead of unsupported", unsupported("women"), example, evals.TooBroad},
		{"rule instead of no audience", noAudience, example, evals.TooBroad},

		{"fewer people", example, `{"answer":"rule","rule":{"conditions":[` + inIstanbul + `,` + cart30 + `,` + notSince + `,` + never + `]}}`, evals.Wrong},
		{"rule instead of everyone", everyone, example, evals.Wrong},
		{"unsupported instead of a rule", example, unsupported("women"), evals.Wrong},
		{"no audience instead of a rule", example, noAudience, evals.Wrong},
		{"no audience instead of unsupported", unsupported("women"), noAudience, evals.Wrong},
		{"one part missing", unsupported("women", "40"), unsupported("women"), evals.Wrong},
		{"a city that we do support", unsupported("women"), unsupported("women in İstanbul"), evals.Wrong},
		{"other city missing", otherCities("Ankara"), everyone, evals.Wrong},
		{"error", example, "", evals.Wrong},
		{"error where no audience was expected", noAudience, "", evals.Wrong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got segment.Answer
			if tt.got != "" {
				got = parse(t, tt.got, cities)
			}
			grade, err := evals.GradeAudience(t.Context(), conn, parse(t, tt.expected, cities), got, now)
			if err != nil || grade != tt.want {
				t.Errorf("grade = %q, %v, want %q", grade, err, tt.want)
			}
		})
	}
}

func TestAudienceCases(t *testing.T) {
	t.Parallel()

	conn, cities := connectWithFakeData(t)
	cases, err := evals.AudienceCases(cities)
	if err != nil {
		t.Fatalf("AudienceCases: %v", err)
	}
	if len(cases) != 5 {
		t.Errorf("%d briefs, want the 5 that the user agreed to", len(cases))
	}
	for _, c := range cases {
		if c.Name == "" || c.Brief == "" {
			t.Errorf("case = %+v, want a name and a brief", c)
		}
		if c.Expected.Type != segment.AnswerRule {
			continue
		}
		// If nobody or everyone matched, a wrong answer could go unnoticed.
		found, err := segment.Count(t.Context(), conn, c.Expected.Rule, now)
		if err != nil || found.Matching == 0 || found.Matching > 5000 {
			t.Errorf("%s: %+v, %v, want some people, but not most", c.Name, found, err)
		}
	}
}

// scriptedModel gives one answer after another and reports them like Claude.
type scriptedModel struct {
	recorder *evals.Recorder
	answers  []string // empty for a failure
	asked    []string
	onAsk    func()
}

func (m *scriptedModel) ProposeAudience(_ context.Context, request segment.Request) ([]byte, error) {
	m.onAsk()
	m.asked = append(m.asked, request.Brief)
	answer := m.answers[0]
	m.answers = m.answers[1:]
	if answer == "" {
		return nil, errors.New("planted-key")
	}
	m.recorder.Reply(llm.Reply{Answer: answer, StopReason: "end_turn", InputTokens: 1_000, OutputTokens: 300})
	return []byte(answer), nil
}

func TestRunAudience(t *testing.T) {
	t.Parallel()

	conn, _ := connectWithFakeData(t)
	var out bytes.Buffer
	recorder := &evals.Recorder{}
	model := &scriptedModel{recorder: recorder, answers: []string{
		example,              // right
		"nonsense", everyone, // the city is ignored, so this is invalid twice
		unsupported("women", "over 40"), // right
		"",                              // fails
		everyone, otherCities("Ankara"), // at first the city is missing, then the audience is too broad
	}}
	recorder.Model = model
	model.onAsk = func() {
		if len(model.asked) == 0 && (!strings.Contains(out.String(), "claude-sonnet-5-6") || !strings.Contains(out.String(), "at most 30 requests")) {
			t.Errorf("output before the first request = %q, want the model and the largest number of requests", &out)
		}
	}

	report, err := evals.RunAudience(t.Context(), &out, conn, recorder, "claude-sonnet-5-6", now)
	if err != nil {
		t.Fatalf("RunAudience: %v", err)
	}
	if len(model.answers) > 0 || len(report.Results) != 5 {
		t.Fatalf("%d answers left and %d results, want none and 5", len(model.answers), len(report.Results))
	}
	if report.Model != "claude-sonnet-5-6" || report.Effort != "medium" || len(report.PromptVersion) != 8 || !report.Date.Equal(now) {
		t.Errorf("report = %+v, want the model, effort, prompt version and date", report)
	}

	var grades []evals.Grade
	var requests []int
	for _, r := range report.Results {
		grades = append(grades, r.Grade)
		requests = append(requests, len(r.Requests))
	}
	if want := []evals.Grade{evals.Right, evals.Wrong, evals.Right, evals.Wrong, evals.TooBroad}; !reflect.DeepEqual(grades, want) {
		t.Errorf("grades = %q, want %q", grades, want)
	}
	if want := []int{1, 2, 1, 1, 2}; !reflect.DeepEqual(requests, want) {
		t.Errorf("requests = %v, want %v", requests, want)
	}

	first := report.Results[0].Requests[0]
	if first.Answer != example || first.StopReason != "end_turn" || first.InputTokens != 1_000 || first.OutputTokens != 300 {
		t.Errorf("request = %+v, want the answer and its tokens", first)
	}
	// 1,000 tokens at $2 and 300 at $10 per million.
	if first.CostUSD == nil || math.Abs(*first.CostUSD-0.005) > 1e-9 {
		t.Errorf("cost = %v, want $0.005", first.CostUSD)
	}
	if got := report.Results[1]; got.Error != "the model gave an invalid answer twice" || got.Requests[1].Correcting == "" {
		t.Errorf("result = %+v, want the error and why the second request was needed", got)
	}
	if got := report.Results[3]; got.Error != "the model failed" {
		t.Errorf("error = %q, want that the model failed", got.Error)
	}

	data, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("write the report: %v", err)
	}
	for name, text := range map[string]string{"report": string(data), "output": out.String()} {
		if strings.Contains(text, "planted") {
			t.Errorf("the %s contains the model's own error: %s", name, text)
		}
	}
	// 6 answers were paid: 6 x $0.005.
	for _, want := range []string{"2 right", "1 too broad", "2 wrong", "$0.0300", "28 briefs"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output = %s\nwant it to contain %q", &out, want)
		}
	}
}

func TestRunAudienceWithUnknownPrice(t *testing.T) {
	t.Parallel()

	conn, _ := connectWithFakeData(t)
	var out bytes.Buffer
	recorder := &evals.Recorder{}
	recorder.Model = &scriptedModel{recorder: recorder, answers: []string{example, example, noAudience, noAudience, noAudience}, onAsk: func() {}}
	report, err := evals.RunAudience(t.Context(), &out, conn, recorder, "claude-new", now)
	if err != nil {
		t.Fatalf("RunAudience: %v", err)
	}
	if got := report.Results[0].Requests[0].CostUSD; got != nil {
		t.Errorf("cost = %v, want none", *got)
	}
	if !strings.Contains(out.String(), "price of claude-new is unknown") || strings.Contains(out.String(), "$") {
		t.Errorf("output = %s, want that the price is unknown", &out)
	}
}

// Whoever stops a run has paid for the answers so far, so they must not get lost.
func TestRunAudienceStopped(t *testing.T) {
	t.Parallel()

	conn, _ := connectWithFakeData(t)
	ctx, stop := context.WithCancel(t.Context())
	recorder := &evals.Recorder{}
	model := &scriptedModel{recorder: recorder, answers: []string{example, example}}
	model.onAsk = func() {
		if len(model.asked) == 1 {
			stop()
		}
	}
	recorder.Model = model
	report, err := evals.RunAudience(ctx, &bytes.Buffer{}, conn, recorder, "claude-sonnet-5-6", now)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want that it was canceled", err)
	}
	if len(report.Results) != 1 || report.Results[0].Grade != evals.Right {
		t.Errorf("results = %+v, want the first one", report.Results)
	}
}

// failingCount breaks after the model has answered.
type failingCount struct{ *pgx.Conn }

func (failingCount) QueryRow(ctx context.Context, _ string, _ ...any) pgx.Row {
	return testdb.Fake{Err: errors.New("planted-host")}.QueryRow(ctx, "")
}

func TestRunAudienceStopsWhenTheDatabaseFails(t *testing.T) {
	t.Parallel()

	conn, _ := connectWithFakeData(t)
	recorder := &evals.Recorder{}
	model := &scriptedModel{recorder: recorder, answers: []string{example, example}, onAsk: func() {}}
	recorder.Model = model
	_, err := evals.RunAudience(t.Context(), &bytes.Buffer{}, failingCount{conn}, recorder, "claude-sonnet-5-6", now)
	if err == nil || strings.Contains(err.Error(), "planted") || len(model.asked) != 1 {
		t.Errorf("error = %v after %d requests, want one without the original error after 1", err, len(model.asked))
	}
}

func connectWithFakeData(t *testing.T) (*pgx.Conn, []string) {
	t.Helper()
	conn := testdb.ConnectWithTables(t)
	if _, err := seed.Fill(t.Context(), conn, now); err != nil {
		t.Fatalf("Fill: %v", err)
	}
	cities, err := segment.Cities(t.Context(), conn)
	if err != nil {
		t.Fatalf("Cities: %v", err)
	}
	return conn, cities
}

func parse(t *testing.T, answer string, cities []string) segment.Answer {
	t.Helper()
	parsed, err := segment.ParseAnswer([]byte(answer), cities)
	if err != nil {
		t.Fatalf("ParseAnswer(%s): %v", answer, err)
	}
	return parsed
}

func unsupported(parts ...string) string {
	return `{"answer":"unsupported","parts":["` + strings.Join(parts, `","`) + `"]}`
}

func otherCities(cities ...string) string {
	return `{"answer":"everyone","other_cities":["` + strings.Join(cities, `","`) + `"]}`
}
