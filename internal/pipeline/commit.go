package pipeline

import "time"

type Commit struct {
	SHA         string
	Subject     string
	Author      string
	CommittedAt time.Time
	Parents     []string
}

func (c Commit) ShortSHA() string {
	return c.SHA[:min(7, len(c.SHA))]
}
