package pipeline

import "time"

type Reviewer struct {
	Name string
	Team bool
}

type Review struct {
	Approved   bool
	ReviewedBy string
	Comment    string
	ReviewedAt time.Time
}

type Approval struct {
	Environment string
	Reviewers   []Reviewer
	Review      *Review
}

func (a Approval) environmentKey() string {
	return Environment{Name: a.Environment}.nameKey()
}
