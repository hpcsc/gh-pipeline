package github

import (
	"fmt"
	"time"
)

type rateLimitError struct {
	reset time.Time
}

func (e rateLimitError) Error() string {
	return fmt.Sprintf("the token used up a rate limit of GitHub, which resets at %s", e.reset.Local().Format("15:04:05 MST"))
}
