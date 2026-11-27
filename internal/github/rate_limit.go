package github

import (
	"errors"
	"time"

	gogithub "github.com/google/go-github/v93/github"
)

type RateLimit struct {
	Limit     int
	Remaining int
	Reset     time.Time
}

func (r RateLimit) WaitBefore(now time.Time, counted int, keptShare float64) time.Duration {
	if counted == 0 || !now.Before(r.Reset) {
		return 0
	}

	untilReset := r.Reset.Sub(now)
	leftAboveKept := r.Remaining - int(keptShare*float64(r.Limit))
	if leftAboveKept <= 0 {
		return untilReset
	}
	return min(untilReset, untilReset*time.Duration(counted)/time.Duration(leftAboveKept))
}

func rateLimitReset(err error) (time.Time, bool) {
	if primary, ok := errors.AsType[*gogithub.RateLimitError](err); ok {
		return primary.Rate.Reset.Time, true
	}

	if secondary, ok := errors.AsType[*gogithub.AbuseRateLimitError](err); ok {
		// GitHub asks for a wait of at least one minute when it gives no wait
		wait := time.Minute
		if secondary.RetryAfter != nil {
			wait = *secondary.RetryAfter
		}
		return time.Now().Add(wait), true
	}

	return time.Time{}, false
}
