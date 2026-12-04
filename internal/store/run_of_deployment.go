package store

import "github.com/hpcsc/gh-pipeline/internal/pipeline"

type RunOfDeployment struct {
	DeploymentID int64
	Held         bool
	HeadSHA      string
	Run          pipeline.Run
}
