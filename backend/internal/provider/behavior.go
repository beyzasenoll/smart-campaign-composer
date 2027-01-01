package provider

import (
	"errors"
	"math/rand/v2"
	"time"
)

// Shares says how many percent of the requests have each problem. The rest succeeds.
type Shares struct {
	Error     float64 // HTTP 500 or 503
	Throttled float64 // HTTP 429
	Rejected  float64 // HTTP 422
	Lost      float64 // the connection breaks, half of them after the message was accepted
	Silent    float64 // no answer, half of them after the message was accepted
}

// Behavior returns a provider's behavior that is random, but has these shares. Answers take 20 to 200 ms.
func (s Shares) Behavior() (Behavior, error) {
	problems := []struct {
		fault Fault
		share float64
	}{
		{Error, s.Error}, {Throttled, s.Throttled}, {Rejected, s.Rejected},
		{Lost, s.Lost / 2}, {LostAfter, s.Lost / 2}, {Silent, s.Silent / 2}, {SilentAfter, s.Silent / 2},
	}
	sum := 0.0
	for _, p := range problems {
		if !(p.share >= 0) { // also for "not a number"
			return Behavior{}, errors.New("a share can't be less than 0")
		}
		sum += p.share
	}
	if sum > 100+1e-9 { // sums like 33.3+66.7 are not exact
		return Behavior{}, errors.New("the shares are more than 100% together")
	}
	return Behavior{
		Fault: func() Fault {
			random := 100 * rand.Float64()
			for _, p := range problems {
				if random < p.share {
					return p.fault
				}
				random -= p.share
			}
			return None
		},
		Delay: func() time.Duration { return 20*time.Millisecond + rand.N(180*time.Millisecond) },
	}, nil
}
