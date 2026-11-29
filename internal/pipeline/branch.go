package pipeline

import "time"

type Branch struct {
	Name        string
	NewestRunAt time.Time
}
