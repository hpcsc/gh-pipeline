package github

import "time"

type RateLimit struct {
	Limit     int
	Remaining int
	Reset     time.Time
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
