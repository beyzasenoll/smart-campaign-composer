//go:build integration

package api_test

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
)

// The whole way with the mock: from the brief to the audience, from there to a draft that is ready, and to a
// version that the marketer has changed.
func TestDraftsForAnAudience(t *testing.T) {
	t.Parallel()

	databaseURL := newShop(t)
	for name, brief := range map[string]string{
		"English": "Remind people in Istanbul who abandoned their cart. Offer 20% off.",
		"Turkish": "Istanbul'daki müşterilere %20 indirim",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			handler, log := newDraftHandler(newPool(t, databaseURL), llm.Mock{})
			request := `{"reader":{"provider":"mock"},"brief":"` + brief + `"`
			rec := postAudience(handler, request+`}`)
			_, selection, found := strings.Cut(strings.TrimSpace(rec.Body.String()), `"selection":`)
			if !found {
				t.Fatalf("response = %s, want a selection", rec.Body)
			}
			selection = strings.TrimSuffix(selection, "}")
			rec = postDrafts(handler, request+`,"audience":`+selection+`}`)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"check":{"ready":true,`) {
				t.Errorf("status %d with %s, want a draft that is ready", rec.Code, rec.Body)
			}

			for sms, ready := range map[string]bool{"Hi {{first_name}} in {{city}}!": true, strings.Repeat("x", 157) + "{{first_name}}": false} /* the name is "Test" */ {
				rec = postCheck(handler, `{"brief":"`+brief+`","audience":`+selection+`,"draft":{"sms":"`+sms+`","subject":"Hi","body":"Hello"}}`)
				var got struct {
					Ready   bool `json:"ready"`
					Preview struct {
						SMS string `json:"sms"`
					} `json:"preview"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || got.Ready != ready {
					t.Errorf("status %d with %s, %v, want ready = %t", rec.Code, rec.Body, err, ready)
				}
				if got.Preview.SMS == "" || strings.Contains(got.Preview.SMS, "{{") {
					t.Errorf("preview = %q, want the text with a real name", got.Preview.SMS)
				}
			}
			if log.Len() > 0 {
				t.Errorf("log = %q, want nothing", log)
			}
		})
	}

	t.Run("nobody can be reached", func(t *testing.T) {
		t.Parallel()
		handler, _ := newDraftHandler(newPool(t, databaseURL), llm.Mock{})
		checkResponse(t, postDrafts(handler, `{"reader":{"provider":"mock"},"brief":"Hello","audience":{"answer":"rule","rule":{"conditions":[`+
			`{"field":"city","operator":"in","cities":["Ankara"]},{"field":"last_purchase","operator":"never"}]}}}`), http.StatusConflict, `{"error":"nobody_reachable"}`)
	})
}
