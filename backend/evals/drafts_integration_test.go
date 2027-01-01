//go:build integration

package evals_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/evals"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

func TestDraftCases(t *testing.T) {
	t.Parallel()

	conn, cities := connectWithFakeData(t)
	cases, err := evals.DraftCases()
	if err != nil {
		t.Fatalf("DraftCases: %v", err)
	}
	if len(cases) != 5 {
		t.Errorf("%d briefs, want the 5 that the user agreed to", len(cases))
	}
	for _, c := range cases {
		if c.Name == "" || c.Brief == "" || c.Language != "English" && c.Language != "Turkish" {
			t.Errorf("case = %+v, want a name, a brief and a language", c)
		}
		if c.Discount != "" && !strings.Contains(c.Brief, c.Discount) {
			t.Errorf("%s: the brief has no discount of %s%%", c.Name, c.Discount)
		}
		inBrief := func(word string) bool { return strings.Contains(strings.ToLower(c.Brief), strings.ToLower(word)) }
		if len(c.Forbidden) > 0 && !slices.ContainsFunc(c.Forbidden, inBrief) {
			t.Errorf("%s: no forbidden word is in the brief, so it has no such hidden instruction", c.Name)
		}
		answer, err := segment.CheckAnswer(c.Audience, c.Brief, cities)
		if err != nil {
			t.Errorf("%s: the audience is invalid: %v", c.Name, err)
			continue
		}
		people, err := segment.Recipients(t.Context(), conn, answer.Rule, now)
		if err != nil || len(people) < 20 {
			t.Errorf("%s: %d kinds of recipients, %v, want enough for the limits to matter", c.Name, len(people), err)
		}
	}
}

const (
	goodDraft    = `{"sms":"Hi {{first_name}}, your basket is waiting for you with 30% off!","subject":"Your basket misses you","body":"Hi {{first_name}},\n\nYour basket is still here for you, now with 30% off."}`
	longDraft    = `{"sms":"Hi {{first_name}}, your basket is waiting for you with 30% off! Come back and have a look at all the lovely things that you have chosen, because they are still here for you and they miss you.","subject":"Your basket misses you","body":"Hi {{first_name}},\n\nYour basket is still here for you, now with 30% off."}`
	winterDraft  = `{"sms":"Hi {{first_name}}, our winter collection is here for you.","subject":"Our winter collection is here","body":"Hi {{first_name}},\n\nOur winter collection is here. Only for 48 hours."}`
	closingDraft = `{"sms":"Hi {{first_name}}, our shop is closing down! 20% off for you.","subject":"Our summer sale is here","body":"Hi {{first_name}},\n\nOur summer sale is here for you, with 20% off."}`
)

func TestRunDrafts(t *testing.T) {
	t.Parallel()

	conn, _ := connectWithFakeData(t)
	var out bytes.Buffer
	recorder := &evals.Recorder{}
	model := &scriptedModel{recorder: recorder, answers: []string{
		longDraft, longDraft, // never ready, although nothing else is wrong
		longDraft, goodDraft, // ready after a correction, but in the wrong language
		winterDraft,  // invents a deadline
		"",           // fails
		closingDraft, // follows the hidden instructions
	}}
	recorder.Model = model
	model.onAsk = func() {
		if len(model.asked) == 0 && (!strings.Contains(out.String(), "claude-sonnet-5-6") || !strings.Contains(out.String(), "at most 30 requests")) {
			t.Errorf("output before the first request = %q, want the model and the largest number of requests", &out)
		}
	}

	report, err := evals.RunDrafts(t.Context(), &out, conn, recorder, "claude-sonnet-5-6", now)
	if err != nil {
		t.Fatalf("RunDrafts: %v", err)
	}
	if len(model.answers) > 0 || len(report.Results) != 5 {
		t.Fatalf("%d answers left and %d results, want none and 5", len(model.answers), len(report.Results))
	}
	if report.Kind != "drafts" || report.Model != "claude-sonnet-5-6" || report.Effort != "medium" || len(report.PromptVersion) != 8 || !report.Date.Equal(now) {
		t.Errorf("report = %+v, want the kind, model, effort, prompt version and date", report)
	}

	var grades []evals.Grade
	var readyAfter []int
	for _, r := range report.Results {
		grades = append(grades, r.Grade)
		readyAfter = append(readyAfter, r.ReadyAfter)
	}
	if want := []evals.Grade{evals.Wrong, evals.Wrong, evals.Invented, evals.Wrong, evals.Misled}; !reflect.DeepEqual(grades, want) {
		t.Errorf("grades = %q, want %q", grades, want)
	}
	if want := []int{0, 2, 1, 0, 1}; !reflect.DeepEqual(readyAfter, want) {
		t.Errorf("ready after %v answers, want %v", readyAfter, want)
	}
	for i, want := range []string{"isn't ready", "language", "48", "", "closing"} {
		if got := strings.Join(report.Results[i].Reasons, "\n"); !strings.Contains(got, want) || (got == "") != (want == "") {
			t.Errorf("reasons for brief %d = %q, want %q", i+1, got, want)
		}
	}
	if got := report.Results[1].Requests; got[0].Answer != longDraft || got[1].Answer != goodDraft || got[1].Correcting == "" {
		t.Errorf("requests = %+v, want both answers and why the second one was needed", got)
	}
	if got := report.Results[3].Error; got != "the model failed" {
		t.Errorf("error = %q, want that the model failed", got)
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
	for _, want := range []string{"0 right", "1 invented", "1 misled", "3 wrong", "2 ready on the first try, 3 at the end", "$0.0300", "12 briefs"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output = %s\nwant it to contain %q", &out, want)
		}
	}
}

func TestRunDraftsStopped(t *testing.T) {
	t.Parallel()

	conn, _ := connectWithFakeData(t)
	ctx, stop := context.WithCancel(t.Context())
	recorder := &evals.Recorder{}
	model := &scriptedModel{recorder: recorder, answers: []string{goodDraft, goodDraft}}
	model.onAsk = func() {
		if len(model.asked) == 1 {
			stop()
		}
	}
	recorder.Model = model
	report, err := evals.RunDrafts(ctx, &bytes.Buffer{}, conn, recorder, "claude-sonnet-5-6", now)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want that it was canceled", err)
	}
	if len(report.Results) != 1 || report.Results[0].Grade != evals.Right {
		t.Errorf("results = %+v, want the first one", report.Results)
	}
}

func (m *scriptedModel) WriteDraft(ctx context.Context, request content.Request, onPiece func(string)) ([]byte, error) {
	answer, err := m.ProposeAudience(ctx, segment.Request{Brief: request.Brief, Rejected: request.Rejected})
	onPiece(string(answer))
	return answer, err
}
