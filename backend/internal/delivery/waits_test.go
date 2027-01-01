package delivery

import (
	"testing"
	"time"
)

func TestWaitAfter(t *testing.T) {
	t.Parallel()

	for i, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		want *= time.Second
		shortest, longest := time.Hour, time.Duration(0)
		for range 1000 {
			wait := waitAfter(i+1, time.Second, time.Minute)
			shortest, longest = min(shortest, wait), max(longest, wait)
		}
		if shortest < want*8/10 || longest > want*12/10 {
			t.Errorf("after attempt %d: %v to %v, want at most 20%% around %v", i+1, shortest, longest, want)
		}
		if longest-shortest < want/10 {
			t.Errorf("after attempt %d: always about %v, want different waits", i+1, longest)
		}
	}
}

func TestParseRetryAfter(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 15, 10, 30, 0, 500_000_000, time.UTC)
	for value, want := range map[string]time.Duration{
		"0":                              0,
		"1":                              time.Second,
		" 120 ":                          2 * time.Minute,
		"86400":                          24 * time.Hour,
		"Sun, 15 Mar 2026 10:30:10 GMT":  9500 * time.Millisecond,
		"Sunday, 15-Mar-26 10:30:10 GMT": 9500 * time.Millisecond, // old formats that HTTP still allows
		"Sun Mar 15 10:30:10 2026":       9500 * time.Millisecond,
		"Sun, 15 Mar 2026 10:30:00 GMT":  0, // already over
		"Mon, 01 Jan 2001 00:00:00 GMT":  0,
	} {
		if got, ok := parseRetryAfter(value, now); !ok || got != want {
			t.Errorf("%q = %v, %t, want %v", value, got, ok, want)
		}
	}
	for _, value := range []string{"", "soon", "-1", "1.5", "+5", "1e3", "99999999999999999999", "31536001", "Sun, 15 Mar 2036 10:30:10 GMT", "2026-03-15T10:30:10Z"} {
		if got, ok := parseRetryAfter(value, now); ok {
			t.Errorf("%q = %v, want that it can't be used", value, got)
		}
	}
}
