//go:build integration

package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
)

// The whole way with the mock: from the brief to the audience, and from there to a draft that is ready.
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
			rec = postDrafts(handler, request+`,"audience":`+strings.TrimSuffix(selection, "}")+`}`)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"check":{"ready":true,`) {
				t.Errorf("status %d with %s, want a draft that is ready", rec.Code, rec.Body)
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
