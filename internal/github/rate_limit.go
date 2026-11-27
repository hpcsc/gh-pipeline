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
	leftAboveUnused := r.Remaining - int(unusedShare*float64(r.Limit))
	if leftAboveUnused <= 0 {
		return untilReset
	}
	return min(untilReset, untilReset*time.Duration(countedInThePass)/time.Duration(leftAboveUnused))
}
