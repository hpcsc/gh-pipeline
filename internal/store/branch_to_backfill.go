package store

import "github.com/hpcsc/gh-pipeline/internal/github"

type BranchToBackfill struct {
	Repository github.Repository
	Branch     string
}
