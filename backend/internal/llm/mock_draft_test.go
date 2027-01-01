package llm_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

func TestMockWritesDraft(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		brief    string
		turkish  bool
		discount string // empty if there is none
	}{
		{"English", "Remind shoppers in Istanbul who abandoned their cart in the last 30 days. Offer 20% off.", false, "20%"},
		{"in words", "Offer 15 percent off to all customers.", false, "15%"},
		{"without a discount", "Tell customers who haven't bought anything in the last 60 days about free shipping.", false, ""},
		{"Turkish", turkishBrief, true, "%30"},
		{"Turkish in capital letters", "ANKARA'DAKİ MÜŞTERİLERE %25 İNDİRİM", true, "%25"},
		{"Turkish without a discount", "Ankara'daki müşterilere hatırlat.", true, ""},
		{"Turkish without a verb", "İstanbul'da oturan.", true, ""},
		{"Turkish without a verb either", "Ankara'da yaşayan.", true, ""},
		{"Turkish in one word", "Ankara'daki.", true, ""},
		{"English with a Turkish letter", "Remind shoppers in İstanbul who abandoned their cart.", false, ""},
		{"Turkish without accents", "Ankara'daki kullanicilara % 10 indirim", true, "%10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				var pieces []string
				start := time.Now()
				data, err := llm.Mock{}.WriteDraft(t.Context(), content.Request{Brief: tt.brief}, func(piece string) { pieces = append(pieces, piece) })
				if err != nil {
					t.Fatalf("WriteDraft: %v", err)
				}
				draft, err := content.ParseDraft(data)
				if err != nil {
					t.Fatalf("ParseDraft(%s): %v", data, err)
				}
				// The longest first name in the fake data. Nobody gets a split SMS either.
				check := content.CheckDraft(draft, []segment.Group{{FirstName: "Muhammed Abdurrahman", City: "Gaziantep", BySMS: 1, ByEmail: 1}})
				if len(check.Problems) > 0 || check.Split != nil {
					t.Errorf("check of %+v = %+v, want it to be ready", draft, check)
				}

				if got := strings.Contains(draft.SMS, "Merhaba") && strings.Contains(draft.Body, "Merhaba"); got != tt.turkish {
					t.Errorf("draft = %+v, want Turkish: %t", draft, tt.turkish)
				}
				discount := regexp.MustCompile(`%?\d+%?`)
				for part, text := range map[string]string{"SMS": draft.SMS, "subject": draft.Subject, "body": draft.Body} {
					if got := discount.FindString(text); got != tt.discount {
						t.Errorf("%s = %q, want the discount %q", part, text, tt.discount)
					}
				}
				if !strings.Contains(draft.SMS, "{{first_name}}") || !strings.Contains(draft.Body, "{{first_name}}") {
					t.Errorf("draft = %+v, want the first name in the SMS and the body", draft)
				}

				if joined := strings.Join(pieces, ""); joined != string(data) {
					t.Errorf("pieces = %q, want the whole answer", pieces)
				}
				if took := time.Since(start); len(pieces) < 20 || took < time.Second || took > 5*time.Second {
					t.Errorf("%d pieces in %v, want at least 20 in 1 to 5 seconds, so that the marketer sees them arrive", len(pieces), took)
				}
			})
		})
	}
}

func TestMockStopsWriting(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, leave := context.WithCancel(t.Context())
		pieces := 0
		_, err := llm.Mock{}.WriteDraft(ctx, content.Request{Brief: "Remind everyone."}, func(string) {
			pieces++
			leave()
		})
		if !errors.Is(err, context.Canceled) || pieces != 1 {
			t.Errorf("error = %v after %d pieces, want canceled after the first", err, pieces)
		}
	})
}
