package github

import (
	"errors"
	"fmt"
	"time"

	gogithub "github.com/google/go-github/v93/github"
)

type RateLimitRefusal struct {
	Until time.Time
}

var _ error = (*RateLimitRefusal)(nil)

func rateLimitRefusalOf(err error) (*RateLimitRefusal, bool) {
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
	return fmt.Sprintf("the token used up a rate limit of GitHub, which resets at %s", r.Until.Local().Format("15:04:05 MST"))
}
