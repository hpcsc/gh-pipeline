package store

import "github.com/hpcsc/gh-pipeline/internal/github"

type RunOfKeptJob struct {
	Repository          github.Repository
	HeadSHA             string
	Held                bool
	MustReadApprovals   bool
	MustReadAnnotations bool
}
