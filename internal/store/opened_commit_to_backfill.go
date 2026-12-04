package store

import "github.com/hpcsc/gh-pipeline/internal/github"

type OpenedCommitToBackfill struct {
	Repository github.Repository
	SHA        string
}
