package delivery

import (
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// waitAfter returns how long to wait before the next attempt: twice as long each time. Every wait is up to 20%
// shorter or longer, so that messages that failed together don't all come back together.
func waitAfter(attempts int, first, longest time.Duration) time.Duration {
	wait := longest
	if doubled := first << (attempts - 1); doubled > 0 && doubled < longest {
		wait = doubled
	}
	return wait*8/10 + rand.N(wait*4/10+1)
}

// A longer pause is surely a mistake.
const longestRetryAfter = 365 * 24 * time.Hour

// parseRetryAfter reads the value of a Retry-After header, which is a number of seconds or a date. It returns false
// if the value can't be used.
func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		wait := time.Duration(seconds) * time.Second
		return wait, wait <= longestRetryAfter
	}
	date, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	wait := max(0, date.Sub(now))
	return wait, wait <= longestRetryAfter
}
