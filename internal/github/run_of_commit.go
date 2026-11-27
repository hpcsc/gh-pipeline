package github

import "github.com/hpcsc/gh-pipeline/internal/pipeline"

type RunOfCommit struct {
	HeadSHA string
	Run     pipeline.Run
}
