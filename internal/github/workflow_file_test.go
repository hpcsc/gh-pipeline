//go:build unit

package github_test

import (
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestWorkflowFile(t *testing.T) {
	t.Run("give concurrency groups", func(t *testing.T) {
		deployFile := "name: Deploy\non: push\nconcurrency: deploy-${{ github.repository }}-${{ github.sha }}\njobs:\n  migrate:\n    concurrency:\n      group: migrate-${{ github.repository_owner }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./migrate\n  smoke:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./smoke\n"

		t.Run("one workflow file gives each of its runs the group of the file and each job the group of its YAML job, with the SHA of the commit of each run, and a file that is not YAML gives none", func(t *testing.T) {
			runs := []github.RunOfCommit{
				{HeadSHA: "4f1c2a9e", Run: pipeline.Run{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Jobs: []pipeline.Job{{ID: 86201106, Name: "migrate"}, {ID: 86201107, Name: "smoke"}}}},
				{HeadSHA: "7b2d3c4f", Run: pipeline.Run{ID: 30433709, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Jobs: []pipeline.Job{{ID: 86201206, Name: "migrate"}}}},
			}

			given := github.WorkflowFile{BlobSHA: "3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f", Content: deployFile}.GiveConcurrencyGroups(runs, github.Repository{Owner: "octo-org", Name: "shop"})
			notYAML := github.WorkflowFile{BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: [push\nconcurrency: release\njobs: {"}.GiveConcurrencyGroups(runs, github.Repository{Owner: "octo-org", Name: "shop"})

			require.Equal(t, []github.RunOfCommit{
				{HeadSHA: "4f1c2a9e", Run: pipeline.Run{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "deploy-octo-org/shop-4f1c2a9e"}, Jobs: []pipeline.Job{
					{ID: 86201106, Name: "migrate", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "migrate-octo-org"}},
					{ID: 86201107, Name: "smoke"},
				}}},
				{HeadSHA: "7b2d3c4f", Run: pipeline.Run{ID: 30433709, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "deploy-octo-org/shop-7b2d3c4f"}, Jobs: []pipeline.Job{
					{ID: 86201206, Name: "migrate", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "migrate-octo-org"}},
				}}},
			}, given)
			require.Equal(t, runs, notYAML)
		})
	})
}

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

	t.Run("give concurrency groups", func(t *testing.T) {
		deployFile := "name: Deploy\non: push\nconcurrency: deploy-${{ github.repository }}-${{ github.sha }}\njobs:\n  migrate:\n    concurrency:\n      group: migrate-${{ github.repository_owner }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./migrate\n  smoke:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./smoke\n  roll-out:\n    strategy:\n      matrix:\n        region: [eu, us]\n    concurrency: roll-out-${{ matrix.region }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./roll-out\n"

		t.Run("gives each run the group of the workflow file at its path and each of its jobs the group of its YAML job, with the full name of the repository and the SHA of the commit, also a workflow_run run, and a group with no name that names an unknown value", func(t *testing.T) {
			files := github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f", Content: deployFile},
				".github/workflows/ci.yml":     {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"},
				".github/workflows/notify.yml": {BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: Notify\non:\n  workflow_run:\n    workflows: [Deploy]\n    types: [completed]\nconcurrency: notify-${{ github.event_name }}\njobs:\n  notify:\n    concurrency: ${{ github.job }}-${{ github.run_id }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./notify\n"},
			}
			runs := []pipeline.Run{
				{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Jobs: []pipeline.Job{
					{ID: 86201107, Name: "smoke"},
					{ID: 86201106, Name: "migrate"},
					{ID: 86201108, Name: "roll-out (eu)"},
				}},
				{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Jobs: []pipeline.Job{{ID: 86201101, Name: "build"}}},
				{ID: 30433704, WorkflowName: "Notify", WorkflowPath: ".github/workflows/notify.yml", Event: "workflow_run", Jobs: []pipeline.Job{{ID: 86201109, Name: "notify"}}},
			}

			given := files.GiveConcurrencyGroups(runs, github.Repository{Owner: "octo-org", Name: "shop"}, "4f1c2a9e")

			require.Equal(t, []pipeline.Run{
				{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "deploy-octo-org/shop-4f1c2a9e"}, Jobs: []pipeline.Job{
					{ID: 86201107, Name: "smoke"},
					{ID: 86201106, Name: "migrate", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "migrate-octo-org"}},
					{ID: 86201108, Name: "roll-out (eu)", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Unknown: "matrix.region"}},
				}},
				{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Jobs: []pipeline.Job{{ID: 86201101, Name: "build"}}},
				{ID: 30433704, WorkflowName: "Notify", WorkflowPath: ".github/workflows/notify.yml", Event: "workflow_run", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "notify-workflow_run"}, Jobs: []pipeline.Job{
					{ID: 86201109, Name: "notify", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "notify-30433704"}},
				}},
			}, given)
		})

		t.Run("leaves the jobs of the runs that it gets as they were", func(t *testing.T) {
			files := github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f", Content: deployFile}}
			deploy := func() []pipeline.Run {
				return []pipeline.Run{{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Jobs: []pipeline.Job{{ID: 86201106, Name: "migrate"}}}}
			}
			runs := deploy()

			files.GiveConcurrencyGroups(runs, github.Repository{Owner: "octo-org", Name: "shop"}, "4f1c2a9e")

			require.Equal(t, deploy(), runs)
		})

		t.Run("a run whose workflow file the files do not hold, or whose file is not YAML, gets no group, and its jobs get none", func(t *testing.T) {
			stored := map[string]github.WorkflowFiles{
				"no file":            {".github/workflows/deploy.yml": {BlobSHA: "3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f", Content: deployFile}},
				"a file not in YAML": {".github/workflows/release.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: [push\nconcurrency: release\njobs: {"}},
			}
			for name, files := range stored {
				t.Run(name, func(t *testing.T) {
					runs := []pipeline.Run{{ID: 30433705, WorkflowName: "Release", WorkflowPath: ".github/workflows/release.yml", Event: "push", Jobs: []pipeline.Job{{ID: 86201106, Name: "migrate"}}}}

					given := files.GiveConcurrencyGroups(runs, github.Repository{Owner: "octo-org", Name: "shop"}, "4f1c2a9e")

					require.Equal(t, runs, given)
				})
			}
		})
	})

	t.Run("readable", func(t *testing.T) {
		files := github.WorkflowFiles{
			".github/workflows/ci.yml":      {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"},
			".github/workflows/release.yml": {BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "on: [push\nconcurrency: release\njobs: {"},
		}

		t.Run("a path whose file the files hold in YAML is readable, and a path whose file they do not hold or whose file is not YAML is not", func(t *testing.T) {
			require.Equal(t, []bool{true, false, false}, []bool{
				files.Readable(".github/workflows/ci.yml"),
				files.Readable(".github/workflows/release.yml"),
				files.Readable(".github/workflows/deploy.yml"),
			})
		})
	})

	t.Run("uses", func(t *testing.T) {
		t.Run("gives the uses value of each caller job of each file once, sorted, and a file that is not YAML gives none", func(t *testing.T) {
			files := github.WorkflowFiles{
				".github/workflows/ci.yml":      {Content: "on: push\njobs:\n  build:\n    uses: ./.github/workflows/build.yml\n"},
				".github/workflows/release.yml": {Content: "on: push\njobs:\n  publish:\n    uses: octo-org/workflows/.github/workflows/publish.yml@v1\n  build:\n    uses: ./.github/workflows/build.yml\n"},
				".github/workflows/deploy.yml":  {Content: "on: push\njobs:\n  deploy:\n    uses: ./.github/workflows/deploy.yml\n"},
				".github/workflows/broken.yml":  {Content: "on: [push\njobs: {"},
			}

			require.Equal(t, []string{
				"./.github/workflows/build.yml",
				"./.github/workflows/deploy.yml",
				"octo-org/workflows/.github/workflows/publish.yml@v1",
			}, files.Uses())
		})
	})

	t.Run("give", func(t *testing.T) {
		t.Run("gives each run its upstream workflows and each job its YAML job, gives a job the environment of its YAML job, else of the reusable workflow that its caller job calls, else of its deployment, and gives no concurrency group", func(t *testing.T) {
			files := github.WorkflowFiles{
				".github/workflows/deploy.yml": {Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\nconcurrency: deploy-production\njobs:\n  smoke:\n    environment: smoke-tests\n    concurrency: smoke-tests\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./smoke\n  deploy-staging:\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: staging\n  deploy-preview:\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: ${{ github.head_ref }}\n"},
			}
			reusable := github.ReusableWorkflowFiles{
				"./.github/workflows/roll-out.yml": {Content: "on: workflow_call\njobs:\n  roll-out:\n    environment: ${{ inputs.environment }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./roll-out\n"},
			}
			deployments := pipeline.Deployments{
				{ID: 1907001, Environment: "Smoke-Tests", JobID: 86201106},
				{ID: 1907002, Environment: "Staging", JobID: 86201107},
				{ID: 1907003, Environment: "preview-54", JobID: 86201111},
			}
			runs := []pipeline.Run{{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run", Jobs: []pipeline.Job{
				{ID: 86201106, Name: "smoke"},
				{ID: 86201107, Name: "deploy-staging / roll-out"},
				{ID: 86201111, Name: "deploy-preview / roll-out"},
			}}}

			given := files.Give(runs, reusable, deployments)

			require.Equal(t, []pipeline.Run{{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run", UpstreamWorkflows: []string{"CI"}, Jobs: []pipeline.Job{
				{ID: 86201106, Name: "smoke", YAMLJob: &pipeline.YAMLJob{Key: "smoke", Name: "smoke"}, Environment: "smoke-tests"},
				{ID: 86201107, Name: "deploy-staging / roll-out", YAMLJob: &pipeline.YAMLJob{Key: "deploy-staging", Name: "deploy-staging"}, Environment: "staging"},
				{ID: 86201111, Name: "deploy-preview / roll-out", YAMLJob: &pipeline.YAMLJob{Key: "deploy-preview", Name: "deploy-preview"}, Environment: "preview-54"},
			}}}, given)
		})
	})
}

func TestReusableWorkflowFiles(t *testing.T) {
	deployFile := "name: Deploy\non: push\njobs:\n  smoke:\n    environment: smoke-tests\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./smoke\n  deploy-staging:\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: staging\n  deploy-production:\n    uses: octo-org/workflows/.github/workflows/release.yml@v2\n    with:\n      environment: production\n  deploy-canary:\n    if: false\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: canary\n  deploy-preview:\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: ${{ github.head_ref }}\n"
	nightlyFile := "name: Nightly\non: schedule\njobs:\n  rehearse:\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: rehearsal\n"
	reusable := github.ReusableWorkflowFiles{
		"./.github/workflows/roll-out.yml":                    {Content: "on: workflow_call\njobs:\n  roll-out:\n    environment: ${{ inputs.environment }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./roll-out\n"},
		"octo-org/workflows/.github/workflows/release.yml@v2": {Content: "on: workflow_call\njobs:\n  release:\n    environment: ${{ inputs.environment }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./release\n"},
	}

	t.Run("give environments", func(t *testing.T) {
		t.Run("gives each job of a reusable workflow the environment that its caller job sends and a skipped caller job the environment of its reusable workflow, a with value with an expression gives none, and a job that has an environment keeps it", func(t *testing.T) {
			files := github.WorkflowFiles{
				".github/workflows/deploy.yml":  {Content: deployFile},
				".github/workflows/nightly.yml": {Content: nightlyFile},
			}
			runs := []pipeline.Run{
				{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Jobs: []pipeline.Job{
					{ID: 86201106, Name: "smoke", Environment: "smoke-tests"},
					{ID: 86201107, Name: "deploy-staging / roll-out"},
					{ID: 86201108, Name: "deploy-production / release"},
					{ID: 86201110, Name: "deploy-canary"},
					{ID: 86201111, Name: "deploy-preview / roll-out"},
				}},
				{ID: 30433704, WorkflowName: "Nightly", WorkflowPath: ".github/workflows/nightly.yml", Event: "schedule", Jobs: []pipeline.Job{
					{ID: 86201109, Name: "rehearse / roll-out"},
				}},
			}

			given := reusable.GiveEnvironments(files, runs)

			require.Equal(t, []pipeline.Run{
				{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Jobs: []pipeline.Job{
					{ID: 86201106, Name: "smoke", Environment: "smoke-tests"},
					{ID: 86201107, Name: "deploy-staging / roll-out", Environment: "staging"},
					{ID: 86201108, Name: "deploy-production / release", Environment: "production"},
					{ID: 86201110, Name: "deploy-canary", Environment: "canary"},
					{ID: 86201111, Name: "deploy-preview / roll-out"},
				}},
				{ID: 30433704, WorkflowName: "Nightly", WorkflowPath: ".github/workflows/nightly.yml", Event: "schedule", Jobs: []pipeline.Job{
					{ID: 86201109, Name: "rehearse / roll-out", Environment: "rehearsal"},
				}},
			}, given)
		})

		t.Run("a job whose run has no workflow file, whose reusable workflow is not held, or whose file is not YAML gets no environment", func(t *testing.T) {
			cases := map[string]struct {
				files    github.WorkflowFiles
				reusable github.ReusableWorkflowFiles
			}{
				"no workflow file":                {files: github.WorkflowFiles{".github/workflows/nightly.yml": {Content: deployFile}}, reusable: reusable},
				"no reusable workflow":            {files: github.WorkflowFiles{".github/workflows/deploy.yml": {Content: deployFile}}, reusable: github.ReusableWorkflowFiles{}},
				"a workflow file not in YAML":     {files: github.WorkflowFiles{".github/workflows/deploy.yml": {Content: "on: [push\njobs: {"}}, reusable: reusable},
				"a reusable workflow not in YAML": {files: github.WorkflowFiles{".github/workflows/deploy.yml": {Content: deployFile}}, reusable: github.ReusableWorkflowFiles{"./.github/workflows/roll-out.yml": {Content: "on: [workflow_call\njobs: {"}}},
			}
			for name, noEnvironment := range cases {
				t.Run(name, func(t *testing.T) {
					runs := []pipeline.Run{{ID: 30433703, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Jobs: []pipeline.Job{{ID: 86201107, Name: "deploy-staging / roll-out"}, {ID: 86201110, Name: "deploy-canary"}}}}

					given := noEnvironment.reusable.GiveEnvironments(noEnvironment.files, runs)

					require.Equal(t, runs, given)
				})
			}
		})
	})
}
