package segment_test

import (
	"encoding/json/v2"
	"reflect"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// The page sends the answer back for the texts, so nothing may get lost on the way.
func TestAnswerSurvivesTheRoundTrip(t *testing.T) {
	t.Parallel()

	cities := []string{"Ankara", "Istanbul", "Izmir"}
	for name, data := range map[string]string{
		"everyone":          `{"answer":"everyone"}`,
		"with other city":   `{"answer":"everyone","other_cities":["Istanbul"]}`,
		"unsupported":       `{"answer":"unsupported","parts":["women"]}`,
		"no audience":       `{"answer":"no_audience"}`,
		"cities":            `{"answer":"rule","rule":{"conditions":[{"field":"city","operator":"not_in","cities":["Ankara","Izmir"]}]},"other_cities":["Istanbul"]}`,
		"no values":         `{"answer":"rule","rule":{"conditions":[{"field":"last_purchase","operator":"never"}]}}`,
		"several":           `{"answer":"rule","rule":{"conditions":[{"field":"signup","operator":"within_days","days":7},{"field":"last_purchase","operator":"not_since_last_cart_add"}]}}`,
		"amount":            `{"answer":"rule","rule":{"conditions":[{"field":"total_spent","operator":"at_least","days":365,"amount":499.90}]}}`,
		"amount of 5 kuruş": `{"answer":"rule","rule":{"conditions":[{"field":"total_spent","operator":"at_most","days":1,"amount":0.05}]}}`,
		"nothing spent":     `{"answer":"rule","rule":{"conditions":[{"field":"total_spent","operator":"at_most","days":1,"amount":0}]}}`,
		"largest amount":    `{"answer":"rule","rule":{"conditions":[{"field":"total_spent","operator":"at_most","days":1,"amount":1000000000}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, err := segment.ParseAnswer([]byte(data), cities)
			if err != nil {
				t.Fatalf("ParseAnswer: %v", err)
			}
			written, err := json.Marshal(want)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			got, err := segment.ParseAnswer(written, cities)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("after writing and reading %s: %+v, %v, want %+v", written, got, err, want)
			}
		})
	}
}
