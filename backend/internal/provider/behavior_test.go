package provider_test

import (
	"math"
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/provider"
)

func TestShares(t *testing.T) {
	t.Parallel()

	shares := provider.Shares{Error: 10, Throttled: 5, Rejected: 2.5, Lost: 20, Silent: 8}
	behavior, err := shares.Behavior()
	if err != nil {
		t.Fatal(err)
	}
	const requests = 200_000
	counts := map[provider.Fault]int{}
	for range requests {
		counts[behavior.Fault()]++
	}
	for fault, want := range map[provider.Fault]float64{
		provider.None: 54.5, provider.Error: 10, provider.Throttled: 5, provider.Rejected: 2.5,
		provider.Lost: 10, provider.LostAfter: 10, provider.Silent: 4, provider.SilentAfter: 4,
	} {
		if got := 100 * float64(counts[fault]) / requests; math.Abs(got-want) > 1 {
			t.Errorf("fault %d: %.1f%%, want %.1f%%", fault, got, want)
		}
	}
	for range 1000 {
		if delay := behavior.Delay(); delay < 20*time.Millisecond || delay > 200*time.Millisecond {
			t.Fatalf("delay = %v, want 20 to 200 ms", delay)
		}
	}
}

func TestSharesAtTheLimits(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		shares provider.Shares
		want   provider.Fault
		valid  bool
	}{
		"nothing goes wrong":    {provider.Shares{}, provider.None, true},
		"everything goes wrong": {provider.Shares{Error: 100}, provider.Error, true},
		"more than everything":  {provider.Shares{Error: 60, Lost: 41}, 0, false},
		"less than nothing":     {provider.Shares{Error: -1}, 0, false},
		"no number":             {provider.Shares{Silent: math.NaN()}, 0, false},
	} {
		behavior, err := tt.shares.Behavior()
		if (err == nil) != tt.valid {
			t.Errorf("%s: error = %v, want valid = %t", name, err, tt.valid)
		}
		if err != nil {
			continue
		}
		for range 10_000 {
			if got := behavior.Fault(); got != tt.want {
				t.Fatalf("%s: fault %d, want %d", name, got, tt.want)
			}
		}
	}
}
