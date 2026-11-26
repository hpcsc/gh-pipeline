//go:build unit

package github_test

import (
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestWorkflowFiles(t *testing.T) {
	t.Run("give upstream workflows", func(t *testing.T) {
		t.Run("gives each workflow_run run the upstream workflows that its workflow file names, and gives a run of another event none, also when its file starts on workflow_run too", func(t *testing.T) {
			files := github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
				".github/workflows/notify.yml": {BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: Notify\non:\n  push:\n    branches: [main]\n  workflow_run:\n    workflows: [Deploy]\n    types: [completed]\njobs:\n  notify:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./notify\n"},
			}
			runs := []pipeline.Run{
				{ID: 30433650, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run"},
				{ID: 30433677, WorkflowName: "Notify", WorkflowPath: ".github/workflows/notify.yml", Event: "push"},
			}

			given := files.GiveUpstreamWorkflows(runs)

			require.Equal(t, []pipeline.Run{
				{ID: 30433650, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run", UpstreamWorkflows: []string{"CI"}},
				{ID: 30433677, WorkflowName: "Notify", WorkflowPath: ".github/workflows/notify.yml", Event: "push"},
			}, given)
		})

		t.Run("a workflow_run run whose workflow file the files do not hold gets no upstream workflows", func(t *testing.T) {
			files := github.WorkflowFiles{
				".github/workflows/notify.yml": {BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: Notify\non:\n  workflow_run:\n    workflows: [Deploy]\n    types: [completed]\njobs:\n  notify:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./notify\n"},
			}
			runs := []pipeline.Run{{ID: 30433650, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run"}}

			given := files.GiveUpstreamWorkflows(runs)

			require.Equal(t, runs, given)
		})

		t.Run("a workflow file that is not YAML gives its runs no upstream workflows", func(t *testing.T) {
			files := github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: [workflow_run\njobs: {"},
			}
			runs := []pipeline.Run{{ID: 30433650, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run"}}

			given := files.GiveUpstreamWorkflows(runs)

			require.Equal(t, runs, given)
		})
	})
}
