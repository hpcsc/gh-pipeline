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

	t.Run("give YAML jobs", func(t *testing.T) {
		ciFile := "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n  test:\n    needs: build\n    strategy:\n      matrix:\n        go: [\"1.26\", \"1.27\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: go test ./...\n"
		lintFile := "name: Lint\non: push\njobs:\n  setup:\n    name: build\n    runs-on: ubuntu-latest\n    steps:\n      - run: make tools\n  lint:\n    name: Lint ${{ matrix.linter }}\n    needs: setup\n    strategy:\n      matrix:\n        linter: [vet, staticcheck]\n    runs-on: ubuntu-latest\n    steps:\n      - run: make lint\n"
		deployFile := "name: Deploy\non: push\njobs:\n  migrate:\n    environment: databases\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./migrate\n  deploy:\n    name: Deploy ${{ matrix.service }}\n    needs: migrate\n    strategy:\n      matrix:\n        service: [api, invoices]\n    environment:\n      name: workers\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"

		t.Run("gives each job of each run the YAML job, the matrix values and the environment that the workflow file of its run gives its name, and a job whose name matches no job of the file none", func(t *testing.T) {
			files := github.WorkflowFiles{
				".github/workflows/ci.yml":     {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: ciFile},
				".github/workflows/lint.yml":   {BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: lintFile},
				".github/workflows/deploy.yml": {BlobSHA: "3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f", Content: deployFile},
			}
			runs := []pipeline.Run{
				{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Jobs: []pipeline.Job{
					{ID: 86201101, Name: "build"},
					{ID: 86201102, Name: "test (1.26)"},
					{ID: 86201103, Name: "Post Set up job"},
				}},
				{ID: 30433702, WorkflowName: "Lint", WorkflowPath: ".github/workflows/lint.yml", Event: "push", Jobs: []pipeline.Job{
					{ID: 86201105, Name: "build"},
					{ID: 86201104, Name: "Lint staticcheck"},
				}},
				{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Jobs: []pipeline.Job{
					{ID: 86201106, Name: "migrate"},
					{ID: 86201107, Name: "Deploy invoices"},
				}},
			}

			given := files.GiveYAMLJobs(runs)

			require.Equal(t, []pipeline.Run{
				{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Jobs: []pipeline.Job{
					{ID: 86201101, Name: "build", YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
					{ID: 86201102, Name: "test (1.26)", YAMLJob: &pipeline.YAMLJob{Key: "test", Name: "test", Needs: []string{"build"}}, MatrixValues: "1.26"},
					{ID: 86201103, Name: "Post Set up job"},
				}},
				{ID: 30433702, WorkflowName: "Lint", WorkflowPath: ".github/workflows/lint.yml", Event: "push", Jobs: []pipeline.Job{
					{ID: 86201105, Name: "build", YAMLJob: &pipeline.YAMLJob{Key: "setup", Name: "build"}},
					{ID: 86201104, Name: "Lint staticcheck", YAMLJob: &pipeline.YAMLJob{Key: "lint", Name: "Lint", Needs: []string{"setup"}}, MatrixValues: "staticcheck"},
				}},
				{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Jobs: []pipeline.Job{
					{ID: 86201106, Name: "migrate", YAMLJob: &pipeline.YAMLJob{Key: "migrate", Name: "migrate"}, Environment: "databases"},
					{ID: 86201107, Name: "Deploy invoices", YAMLJob: &pipeline.YAMLJob{Key: "deploy", Name: "Deploy", Needs: []string{"migrate"}}, MatrixValues: "invoices", Environment: "workers"},
				}},
			}, given)
		})

		t.Run("a run whose workflow file the files do not hold, or whose file is not YAML, keeps its jobs as they are", func(t *testing.T) {
			stored := map[string]github.WorkflowFiles{
				"no file":            {".github/workflows/deploy.yml": {BlobSHA: "3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f", Content: deployFile}},
				"a file not in YAML": {".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: [push\njobs: {"}},
			}
			for name, files := range stored {
				t.Run(name, func(t *testing.T) {
					runs := []pipeline.Run{{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Jobs: []pipeline.Job{{ID: 86201101, Name: "build"}, {ID: 86201106, Name: "migrate"}}}}

					given := files.GiveYAMLJobs(runs)

					require.Equal(t, runs, given)
				})
			}
		})
	})
}
