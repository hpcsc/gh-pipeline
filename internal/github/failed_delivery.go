package github

import "time"

type FailedDelivery struct {
	ID       string
	FailedAt time.Time
	tryID    int64
}
