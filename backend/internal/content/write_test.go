package content_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

const (
	brief    = "Remind my secret shoppers"
	everyone = `{"answer":"everyone"}`
)

var (
	readyDraft = content.Draft{SMS: "Hi {{first_name}}", Subject: "News", Body: "Hello \"you\" 🙂\nBye"}
	longDraft  = content.Draft{SMS: "secret text " + strings.Repeat("a", 160), Subject: "News {{email}}", Body: "Hello"}
)

// reply is what the fake model does in one attempt.
type reply struct {
	answer string
	err    error
	after  time.Duration
	never  bool // waits until it is canceled
}

// fakeModel gives one reply per attempt, character by character, and remembers what it was asked.
type fakeModel struct {
	replies  []reply
	requests []content.Request
}

func (m *fakeModel) WriteDraft(ctx context.Context, request content.Request, onPiece func(string)) ([]byte, error) {
	m.requests = append(m.requests, request)
	if len(m.requests) > len(m.replies) {
		return nil, errors.New("the model was asked too often")
	}
	r := m.replies[len(m.requests)-1]
	for _, character := range r.answer {
		onPiece(string(character))
	}
	var answered <-chan time.Time // blocks forever if nil
	if !r.never {
		answered = time.After(r.after)
	}
	select {
	case <-answered:
		return []byte(r.answer), r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// watcher remembers what the marketer would see at the moment, and how often a draft was corrected.
type watcher struct {
	shown     content.Draft
	parts     []content.Part // in the order in which they first appeared
	pieces    int
	corrected int
}

func (w *watcher) Text(part content.Part, piece string) {
	target := map[content.Part]*string{content.SMS: &w.shown.SMS, content.Subject: &w.shown.Subject, content.Body: &w.shown.Body}[part]
	if *target == "" {
		w.parts = append(w.parts, part)
	}
	*target += piece
	w.pieces++
}

func (w *watcher) Correcting() {
	w.shown, w.parts = content.Draft{}, nil
	w.corrected++
}

func toJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWriteShowsTheDraftWhileItIsWritten(t *testing.T) {
	t.Parallel()

	for name, answer := range map[string]string{
		"plain":   toJSON(t, readyDraft),
		"escaped": `{ "sms" : "Hi {{first_name}}", "subject":"\u004eews", "body":"Hello \"you\" \ud83d\ude42\nBye"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model, w := &fakeModel{replies: []reply{{answer: answer}}}, &watcher{}
			got, check, err := content.Write(t.Context(), testdb.Fake{}, model, brief, []byte(everyone), time.Now(), w)
			if err != nil || got != readyDraft || len(check.Problems) > 0 {
				t.Fatalf("Write = %+v, %+v, %v, want the draft without problems", got, check, err)
			}
			if w.shown != readyDraft {
				t.Errorf("shown = %+v, want %+v", w.shown, readyDraft)
			}
			if want := []content.Part{content.SMS, content.Subject, content.Body}; !reflect.DeepEqual(w.parts, want) {
				t.Errorf("parts appeared in the order %v, want %v", w.parts, want)
			}
			// The model gave one character at a time, so almost every one is a piece of its own.
			if w.pieces < 30 {
				t.Errorf("the draft arrived in only %d pieces", w.pieces)
			}
			if w.corrected > 0 {
				t.Error("a ready draft was corrected")
			}
			if want := []content.Request{{Brief: brief}}; !reflect.DeepEqual(model.requests, want) {
				t.Errorf("requests = %+v, want %+v", model.requests, want)
			}
		})
	}
}

func TestWriteAsksForOneCorrection(t *testing.T) {
	t.Parallel()

	unusable := &segment.Rejection{Answer: []byte(`{"sms":"Hi`), Reason: "the answer was too long and was cut off"}
	long, ready := toJSON(t, longDraft), toJSON(t, readyDraft)
	tests := []struct {
		name        string
		first       reply
		second      reply
		wantReasons []string
		want        content.Draft
		wantReady   bool
		wantErr     error
	}{
		{"not ready", reply{answer: long}, reply{answer: ready},
			[]string{"sms", "172", "160", "subject", "{{email}}"}, readyDraft, true, nil},
		{"cut off", reply{answer: `{"sms":"Hi`, err: unusable}, reply{answer: ready}, []string{"cut off"}, readyDraft, true, nil},
		{"not JSON", reply{answer: "Here you go"}, reply{answer: ready}, []string{"not a valid draft"}, readyDraft, true, nil},
		{"text missing", reply{answer: `{"sms":"a","subject":"b"}`}, reply{answer: ready}, []string{"body is missing"}, readyDraft, true, nil},
		{"text is null", reply{answer: `{"sms":"a","subject":null,"body":"c"}`}, reply{answer: ready}, []string{"subject is missing"}, readyDraft, true, nil},
		{"something added", reply{answer: `{"sms":"a","subject":"b","body":"c","approved":true}`}, reply{answer: ready}, []string{"approved"}, readyDraft, true, nil},

		{"never ready", reply{answer: long}, reply{answer: long}, []string{"172"}, longDraft, false, nil},
		// A draft with problems can still be corrected by hand, so it is better than none.
		{"not ready, then cut off", reply{answer: long}, reply{err: unusable}, []string{"172"}, longDraft, false, nil},
		{"never usable", reply{answer: "a"}, reply{err: unusable}, []string{"not a valid draft"}, content.Draft{}, false, segment.ErrInvalidAnswer},
		{"refused the second time", reply{answer: long}, reply{err: segment.ErrRefused}, []string{"172"}, content.Draft{}, false, segment.ErrRefused},
		{"failed the second time", reply{answer: long}, reply{err: errors.New("secret")}, []string{"172"}, content.Draft{}, false, segment.ErrModelFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			model, w := &fakeModel{replies: []reply{tt.first, tt.second}}, &watcher{}
			got, check, err := content.Write(t.Context(), testdb.Fake{}, model, brief, []byte(everyone), time.Now(), w)
			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Errorf("Write = %+v, %v, want %+v, %v", got, err, tt.want, tt.wantErr)
			}
			if ready := err == nil && len(check.Problems) == 0; ready != tt.wantReady {
				t.Errorf("problems = %+v, want ready: %t", check.Problems, tt.wantReady)
			}
			if err != nil && strings.Contains(err.Error(), "secret") {
				t.Errorf("error = %q, which quotes the model", err)
			}
			if w.corrected != 1 || len(model.requests) != 2 {
				t.Fatalf("%d corrections and %d requests, want 1 and 2", w.corrected, len(model.requests))
			}
			second := model.requests[1]
			if second.Brief != brief || second.Rejected == nil {
				t.Fatalf("second request = %+v, want the same brief and what was wrong", second)
			}
			for _, want := range tt.wantReasons {
				if !strings.Contains(second.Rejected.Reason, want) {
					t.Errorf("reason = %q, want it to contain %q", second.Rejected.Reason, want)
				}
			}
			if tt.first.answer != "" && string(second.Rejected.Answer) != tt.first.answer {
				t.Errorf("rejected answer = %q, want %q", second.Rejected.Answer, tt.first.answer)
			}
		})
	}
}

func TestWriteWithoutDraft(t *testing.T) {
	t.Parallel()

	broken := errors.New("no database")
	ready := []reply{{answer: toJSON(t, readyDraft)}}
	tests := []struct {
		name      string
		database  testdb.Fake
		audience  string
		replies   []reply
		wantErr   error
		wantAsked int
	}{
		{"refused", testdb.Fake{}, everyone, []reply{{err: segment.ErrRefused}}, segment.ErrRefused, 1},
		{"failed", testdb.Fake{}, everyone, []reply{{err: errors.New("secret")}}, segment.ErrModelFailed, 1},
		{"database down", testdb.Fake{Err: broken}, everyone, ready, broken, 0},
		{"nobody can be reached", testdb.Fake{Empty: true}, everyone, ready, content.ErrNobodyReachable, 0},
		{"audience isn't JSON", testdb.Fake{}, `everyone`, ready, content.ErrInvalidAudience, 0},
		{"audience is null", testdb.Fake{}, `null`, ready, content.ErrInvalidAudience, 0},
		{"no audience", testdb.Fake{}, `{"answer":"no_audience"}`, ready, content.ErrInvalidAudience, 0},
		{"unsupported audience", testdb.Fake{}, `{"answer":"unsupported","parts":["women"]}`, ready, content.ErrInvalidAudience, 0},
		{"unknown city", testdb.Fake{}, `{"answer":"rule","rule":{"conditions":[{"field":"city","operator":"in","cities":["Atlantis"]}]}}`, ready, content.ErrInvalidAudience, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			model := &fakeModel{replies: tt.replies}
			got, _, err := content.Write(t.Context(), tt.database, model, brief, []byte(tt.audience), time.Now(), &watcher{})
			if !errors.Is(err, tt.wantErr) || got != (content.Draft{}) {
				t.Errorf("Write = %+v, %v, want only the error %v", got, err, tt.wantErr)
			}
			if len(model.requests) != tt.wantAsked {
				t.Errorf("the model was asked %d times, want %d", len(model.requests), tt.wantAsked)
			}
		})
	}

	t.Run("audience ignores a city in the brief", func(t *testing.T) {
		t.Parallel()
		_, _, err := content.Write(t.Context(), testdb.Fake{}, &fakeModel{}, "Remind people in Istanbul", []byte(everyone), time.Now(), &watcher{})
		if !errors.Is(err, content.ErrInvalidAudience) {
			t.Errorf("error = %v, want %v", err, content.ErrInvalidAudience)
		}
	})
}

func TestWriteTimeLimit(t *testing.T) {
	t.Parallel()

	long, ready := toJSON(t, longDraft), toJSON(t, readyDraft)
	tests := []struct {
		name    string
		replies []reply
		want    time.Duration
		wantErr error
	}{
		{"never answers", []reply{{never: true}}, 60 * time.Second, segment.ErrModelTimeout},
		{"both attempts share the time", []reply{{answer: long, after: 40 * time.Second}, {never: true}}, 60 * time.Second, segment.ErrModelTimeout},
		{"slow", []reply{{answer: long, after: 30 * time.Second}, {answer: ready, after: 29 * time.Second}}, 59 * time.Second, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				_, _, err := content.Write(t.Context(), testdb.Fake{}, &fakeModel{replies: tt.replies}, brief, []byte(everyone), start, &watcher{})
				if took := time.Since(start); took != tt.want || !errors.Is(err, tt.wantErr) {
					t.Errorf("error = %v after %v, want %v after %v", err, took, tt.wantErr, tt.want)
				}
			})
		})
	}
}

func TestWriteStopsWhenTheMarketerLeaves(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, leave := context.WithCancel(t.Context())
		time.AfterFunc(5*time.Second, leave)
		start := time.Now()
		_, _, err := content.Write(ctx, testdb.Fake{}, &fakeModel{replies: []reply{{never: true}}}, brief, []byte(everyone), start, &watcher{})
		if !errors.Is(err, context.Canceled) || time.Since(start) != 5*time.Second {
			t.Errorf("error = %v after %v, want canceled after 5s", err, time.Since(start))
		}
	})
}

func TestRecheck(t *testing.T) {
	t.Parallel()

	broken := errors.New("no database")
	tests := []struct {
		name     string
		database testdb.Fake
		audience string
		draft    content.Draft
		want     []content.ProblemKind
		wantErr  error
	}{
		{"ready", testdb.Fake{}, everyone, readyDraft, nil, nil},
		{"not ready", testdb.Fake{}, everyone, longDraft, []content.ProblemKind{content.TooLong, content.UnknownVariable}, nil},
		{"invalid audience", testdb.Fake{}, `{"answer":"no_audience"}`, readyDraft, nil, content.ErrInvalidAudience},
		{"nobody can be reached", testdb.Fake{Empty: true}, everyone, readyDraft, nil, content.ErrNobodyReachable},
		{"database down", testdb.Fake{Err: broken}, everyone, readyDraft, nil, broken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := content.Recheck(t.Context(), tt.database, brief, []byte(tt.audience), tt.draft, time.Now())
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v", err, tt.wantErr)
			}
			var kinds []content.ProblemKind
			for _, p := range got.Problems {
				kinds = append(kinds, p.Kind)
			}
			if !reflect.DeepEqual(kinds, tt.want) {
				t.Errorf("problems = %+v, want %q", got.Problems, tt.want)
			}
			if hasPreview := got.Preview.SMS == tt.draft.For(segment.Group{FirstName: "Ada", City: "Istanbul"}).SMS; hasPreview != (err == nil) {
				t.Errorf("preview = %+v with error %v", got.Preview, err)
			}
		})
	}

	t.Run("audience ignores a city in the brief", func(t *testing.T) {
		t.Parallel()
		_, err := content.Recheck(t.Context(), testdb.Fake{}, "Remind people in Istanbul", []byte(everyone), readyDraft, time.Now())
		if !errors.Is(err, content.ErrInvalidAudience) {
			t.Errorf("error = %v, want %v", err, content.ErrInvalidAudience)
		}
	})
}

// The page waits for 12 seconds, so it gets this error and doesn't have to guess.
func TestRecheckTimeout(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		_, err := content.Recheck(t.Context(), testdb.Fake{Hangs: true}, brief, []byte(everyone), readyDraft, time.Now())
		if took := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || took != 10*time.Second {
			t.Errorf("error = %v after %v, want a timeout after 10 seconds", err, took)
		}
	})
}

// Claude writes the texts in the order of the schema, so the order matters.
func TestDraftSchema(t *testing.T) {
	t.Parallel()

	want := `{"additionalProperties":false,"properties":{"sms":{"type":"string"},"subject":{"type":"string"},"body":{"type":"string"}},` +
		`"required":["sms","subject","body"],"type":"object"}`
	got, err := json.Marshal(content.DraftSchema(), json.Deterministic(true))
	if err != nil || string(got) != want {
		t.Errorf("schema = %s, %v, want %s", got, err, want)
	}
}
