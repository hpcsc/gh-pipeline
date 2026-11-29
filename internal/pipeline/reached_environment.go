package pipeline

import "time"

type ReachedEnvironment struct {
	Environment Environment
	TimeToReach time.Duration
}
