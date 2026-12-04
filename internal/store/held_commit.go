package store

import "github.com/hpcsc/gh-pipeline/internal/pipeline"

type HeldCommit struct {
	pipeline.Commit
	OnDefaultBranch    bool
	OnBackfilledBranch bool
	ToBackfill         bool
}
