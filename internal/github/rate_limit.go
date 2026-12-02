package github

import (
	"net/http"
	"strconv"
	"time"
)

type RateLimit struct {
	Limit     int
	Remaining int
	Reset     time.Time
}

func rateLimitOf(response *http.Response) (RateLimit, bool) {
	// GitHub gives the answer of a refused token the rate limit of a request with no token
	if response.StatusCode == http.StatusUnauthorized {
		return RateLimit{}, false
	}
	limit, limitErr := strconv.Atoi(response.Header.Get("X-RateLimit-Limit"))
	remaining, remainingErr := strconv.Atoi(response.Header.Get("X-RateLimit-Remaining"))
	reset, resetErr := strconv.Atoi(response.Header.Get("X-RateLimit-Reset"))
	if limitErr != nil || remainingErr != nil || resetErr != nil {
		return RateLimit{}, false
	}
	return RateLimit{Limit: limit, Remaining: remaining, Reset: time.Unix(int64(reset), 0)}, true
}

func (r RateLimit) waitAfterPass(now time.Time, countedInThePass int, unusedShare float64) time.Duration {
	if countedInThePass == 0 || !now.Before(r.Reset) {
		return 0
	}

	untilReset := r.Reset.Sub(now)
	leftAboveUnused := r.callsAboveUnusedShare(unusedShare)
	if leftAboveUnused <= 0 {
		return untilReset
	}
	return min(untilReset, untilReset*time.Duration(countedInThePass)/time.Duration(leftAboveUnused))
}

func (r RateLimit) Refusal(unusedShare float64, now time.Time) *RateLimitRefusal {
	if r.callsAboveUnusedShare(unusedShare) > 0 || !now.Before(r.Reset) {
		return nil
	}
	return &RateLimitRefusal{Until: r.Reset, unusedShare: unusedShare}
}

func (r RateLimit) callsAboveUnusedShare(unusedShare float64) int {
	return r.Remaining - int(unusedShare*float64(r.Limit))
}
