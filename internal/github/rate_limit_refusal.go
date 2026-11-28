package github

import (
	"errors"
	"fmt"
	"math"
	"time"

	gogithub "github.com/google/go-github/v93/github"
)

type RateLimitRefusal struct {
	Until       time.Time
	unusedShare float64
}

var _ error = (*RateLimitRefusal)(nil)

func rateLimitRefusalOf(err error) (*RateLimitRefusal, bool) {
	if ofTheStop, ok := errors.AsType[*RateLimitRefusal](err); ok {
		return ofTheStop, true
	}

	if primary, ok := errors.AsType[*gogithub.RateLimitError](err); ok {
		return &RateLimitRefusal{Until: primary.Rate.Reset.Time}, true
	}

	if secondary, ok := errors.AsType[*gogithub.AbuseRateLimitError](err); ok {
		// GitHub asks for a wait of at least one minute when it gives no wait
		wait := time.Minute
		if secondary.RetryAfter != nil {
			wait = *secondary.RetryAfter
		}
		return &RateLimitRefusal{Until: time.Now().Add(wait)}, true
	}

	return nil, false
}

func (r *RateLimitRefusal) Error() string {
	resetsAt := r.Until.Local().Format("15:04:05 MST")
	if r.unusedShare > 0 {
		return fmt.Sprintf("the token has no calls left above the %.0f%% of its rate limit that the board leaves to the other users of the token until the reset at %s", math.Round(r.unusedShare*100), resetsAt)
	}
	return fmt.Sprintf("the token used up a rate limit of GitHub, which resets at %s", resetsAt)
}
