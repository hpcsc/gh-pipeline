//go:build unit

package workflow_test

import (
	"strings"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/workflow"
	"github.com/stretchr/testify/require"
)

func TestWorkflow(t *testing.T) {
	t.Run("parse", func(t *testing.T) {
		t.Run("a workflow that starts on workflow_run gives the workflows of its list in the order of the file", func(t *testing.T) {
			parsed, err := workflow.Parse([]byte(`
name: Notify
on:
  workflow_dispatch:
  push:
    branches: [main]
  workflow_run:
    workflows: [Deploy, CI]
    types: [completed]
jobs:
  notify:
    runs-on: ubuntu-latest
    steps:
      - run: echo done
`))

			require.NoError(t, err)
			require.Equal(t, []string{"Deploy", "CI"}, parsed.UpstreamWorkflows)
		})

		t.Run("a workflow that does not start on workflow_run has no upstream workflows", func(t *testing.T) {
			parsed, err := workflow.Parse([]byte(`
name: CI
on:
  push:
    branches: [main]
  pull_request:
  workflow_dispatch:
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
`))

			require.NoError(t, err)
			require.Empty(t, parsed.UpstreamWorkflows)
		})

		t.Run("a workflow with a key that actionlint does not know still gives its upstream workflows", func(t *testing.T) {
			parsed, err := workflow.Parse([]byte(`
name: Deploy
on:
  workflow_run:
    workflows: [CI]
    types: [completed]
not-a-workflow-key: true
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`))

			require.NoError(t, err)
			require.Equal(t, []string{"CI"}, parsed.UpstreamWorkflows)
		})

		t.Run("content that is not YAML is an error", func(t *testing.T) {
			_, err := workflow.Parse([]byte("on: [push\njobs: {"))

			require.Error(t, err)
		})

		t.Run("gives each job with its key and its needs, whether needs is one key or a list", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  test:
    needs: build
    runs-on: ubuntu-latest
    steps:
      - run: make test
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  publish:
    needs: [build, test]
    runs-on: ubuntu-latest
    steps:
      - run: make publish
`)

			require.Equal(t, []match{
				{YAMLJob: pipeline.YAMLJob{Key: "test", Name: "test", Needs: []string{"build"}}, Found: true},
				{YAMLJob: pipeline.YAMLJob{Key: "build", Name: "build"}, Found: true},
				{YAMLJob: pipeline.YAMLJob{Key: "publish", Name: "publish", Needs: []string{"build", "test"}}, Found: true},
			}, []match{yamlJobOf(parsed, "test"), yamlJobOf(parsed, "build"), yamlJobOf(parsed, "publish")})
		})

		t.Run("a need written in another case names the key as the file writes it, a key named twice counts once, and a need of a key that the file does not have stays as it is", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  Build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  deploy:
    needs: [build, smoke-test, Build, build]
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)

			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "deploy", Name: "deploy", Needs: []string{"Build", "smoke-test"}}, Found: true}, yamlJobOf(parsed, "deploy"))
		})

		t.Run("the name of a YAML job is its name in the file with each expression taken out, or its key when it has no name or its name holds only expressions", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    name: Build the app
    runs-on: ubuntu-latest
    steps:
      - run: make
  deploy:
    name: Deploy ${{ matrix.service }}  to ${{ matrix.region }}
    strategy:
      matrix:
        service: [api, web]
        region: [eu-west-1]
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  lint:
    runs-on: ubuntu-latest
    steps:
      - run: make lint
  notify:
    name: ${{ inputs.title }}
    runs-on: ubuntu-latest
    steps:
      - run: ./notify
`)

			require.Equal(t, []pipeline.YAMLJob{
				{Key: "build", Name: "Build the app"},
				{Key: "deploy", Name: "Deploy to"},
				{Key: "lint", Name: "lint"},
				{Key: "notify", Name: "notify"},
			}, []pipeline.YAMLJob{
				yamlJobOf(parsed, "Build the app").YAMLJob,
				yamlJobOf(parsed, "Deploy api  to eu-west-1").YAMLJob,
				yamlJobOf(parsed, "lint").YAMLJob,
				yamlJobOf(parsed, "Release notes").YAMLJob,
			})
		})
	})

	t.Run("YAML job of", func(t *testing.T) {
		t.Run("a name matches the job whose name it is, and the name of a job with no name is its key", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    name: Build the app
    runs-on: ubuntu-latest
    steps:
      - run: make
  lint:
    needs: build
    runs-on: ubuntu-latest
    steps:
      - run: make lint
`)

			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "build", Name: "Build the app"}, Found: true}, yamlJobOf(parsed, "Build the app"))
			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "lint", Name: "lint", Needs: []string{"build"}}, Found: true}, yamlJobOf(parsed, "lint"))
		})

		t.Run("the first job in the order of the file whose pattern matches the full name gives the key", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    name: Build
    runs-on: ubuntu-latest
    steps:
      - run: make
  rollout:
    name: Deploy ${{ inputs.environment }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  deploy-region:
    name: Deploy ${{ inputs.region }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy region
  deploy-production:
    name: Deploy production
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy production
  docs:
    name: Build docs
    runs-on: ubuntu-latest
    steps:
      - run: make docs
  image:
    name: Docker Build
    runs-on: ubuntu-latest
    steps:
      - run: docker build .
`)

			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "rollout", Name: "Deploy"}, Found: true}, yamlJobOf(parsed, "Deploy production"))
			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "docs", Name: "Build docs"}, Found: true}, yamlJobOf(parsed, "Build docs"))
			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "image", Name: "Docker Build"}, Found: true}, yamlJobOf(parsed, "Docker Build"))
		})

		t.Run("a job that calls a reusable workflow matches its name, a slash and any name, and its name alone, and the called name is not a matrix value", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  deploy:
    name: Deploy ${{ matrix.environment }}
    needs: build
    strategy:
      matrix:
        environment: [staging, production]
    uses: octo-org/workflows/.github/workflows/deploy.yml@v2
`)
			deploy := pipeline.YAMLJob{Key: "deploy", Name: "Deploy", Needs: []string{"build"}}

			require.Equal(t, match{YAMLJob: deploy, MatrixValues: "staging", Found: true}, yamlJobOf(parsed, "Deploy staging / Roll out"))
			require.Equal(t, match{YAMLJob: deploy, MatrixValues: "production", Found: true}, yamlJobOf(parsed, "Deploy production"))
			require.Equal(t, match{}, yamlJobOf(parsed, "build / Roll out"))
		})

		t.Run("a job of a matrix whose name has no expression matches its name or its key with its values in brackets, as GitHub names it", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  analyze:
    strategy:
      matrix:
        language: [go, javascript]
    runs-on: ubuntu-latest
    steps:
      - run: codeql analyze
  test:
    name: Test
    strategy:
      matrix:
        os: [ubuntu-latest, macos-latest]
        go: ["1.26", "1.27"]
    runs-on: ${{ matrix.os }}
    steps:
      - run: go test ./...
  release:
    strategy:
      matrix:
        target: [linux, darwin]
    uses: octo-org/workflows/.github/workflows/release.yml@v1
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  deploy:
    name: Deploy ${{ matrix.service }} to production
    strategy:
      matrix:
        service: [api, web]
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)

			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "analyze", Name: "analyze"}, MatrixValues: "go", Found: true}, yamlJobOf(parsed, "analyze (go)"))
			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "analyze", Name: "analyze"}, Found: true}, yamlJobOf(parsed, "analyze"))
			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "test", Name: "Test"}, MatrixValues: "macos-latest, 1.27", Found: true}, yamlJobOf(parsed, "Test (macos-latest, 1.27)"))
			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "release", Name: "release"}, MatrixValues: "darwin", Found: true}, yamlJobOf(parsed, "release (darwin) / Publish"))
			require.Equal(t, match{}, yamlJobOf(parsed, "build (linux)"))
			require.Equal(t, match{}, yamlJobOf(parsed, "Deploy api to production (api)"))
		})

		t.Run("the wildcards give the matrix values of a job of a matrix in the order of the name, and a job with no matrix has none", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  deploy:
    name: Deploy ${{ matrix.service }} to ${{ matrix.region }}
    strategy:
      matrix:
        service: [api, web]
        region: [eu-west-1, us-east-1]
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  notify:
    name: Notify ${{ inputs.channel }}
    strategy:
      fail-fast: false
    runs-on: ubuntu-latest
    steps:
      - run: ./notify
`)

			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "deploy", Name: "Deploy to"}, MatrixValues: "web, us-east-1", Found: true}, yamlJobOf(parsed, "Deploy web to us-east-1"))
			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "notify", Name: "Notify"}, Found: true}, yamlJobOf(parsed, "Notify ops"))
		})

		t.Run("the raw name of a skipped matrix job matches its job and gives no matrix value", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  deploy:
    name: Deploy ${{ matrix.service }} to production
    if: github.ref == 'refs/heads/main'
    strategy:
      matrix:
        service: [api, web]
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)

			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "deploy", Name: "Deploy to production"}, Found: true}, yamlJobOf(parsed, "Deploy ${{ matrix.service }} to production"))
		})

		t.Run("each character of a name other than a wildcard matches only itself", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    name: Build v1.2 [arm*] (+x)?
    runs-on: ubuntu-latest
    steps:
      - run: make
`)
			build := match{YAMLJob: pipeline.YAMLJob{Key: "build", Name: "Build v1.2 [arm*] (+x)?"}, Found: true}

			require.Equal(t, build, yamlJobOf(parsed, "Build v1.2 [arm*] (+x)?"))
			require.Equal(t, match{}, yamlJobOf(parsed, "Build v1x2 [arm*] (+x)?"))
			require.Equal(t, match{}, yamlJobOf(parsed, "Build v1.2 [armm] (+x)?"))
			require.Equal(t, match{}, yamlJobOf(parsed, "Build v1.2 [arm*] (++x)"))
			require.Equal(t, match{}, yamlJobOf(parsed, "Build v1.2 a (+x)?"))
		})

		t.Run("a job whose name holds more than ten expressions matches no name, so a workflow file cannot make the pattern of a name large", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  eleven:
    name: `+strings.Repeat("${{ inputs.part }}+", 10)+`${{ inputs.part }}
    runs-on: ubuntu-latest
    steps:
      - run: make
  ten:
    name: `+strings.Repeat("${{ inputs.part }}-", 9)+`${{ inputs.part }}
    runs-on: ubuntu-latest
    steps:
      - run: make
`)

			require.Equal(t, match{}, yamlJobOf(parsed, "a+b+c+d+e+f+g+h+i+j+k"))
			require.Equal(t, match{YAMLJob: pipeline.YAMLJob{Key: "ten", Name: "---------"}, Found: true}, yamlJobOf(parsed, "a-b-c-d-e-f-g-h-i-j"))
		})

		t.Run("a name that matches no job gives no key", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
`)

			require.Equal(t, match{}, yamlJobOf(parsed, "Build the app"))
		})
	})

	t.Run("environment of", func(t *testing.T) {
		t.Run("a job gives the environment that it names as a name alone or as a map with a name, in the spelling of the file", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  staging:
    environment: Staging-EU
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy staging
  production:
    environment:
      name: Production
      url: https://example.com
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy production
`)

			require.Equal(t, []string{"Staging-EU", "Production"}, []string{parsed.EnvironmentOf("staging"), parsed.EnvironmentOf("production")})
		})

		t.Run("each job of a matrix and the raw name of a skipped job of a matrix give the environment of their YAML job", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  deploy:
    name: Deploy ${{ matrix.service }}
    strategy:
      matrix:
        service: [api, invoices]
    environment: workers
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  migrate:
    strategy:
      matrix:
        database: [orders, ledger]
    environment: databases
    runs-on: ubuntu-latest
    steps:
      - run: ./migrate
`)

			require.Equal(t, []string{"workers", "workers", "workers", "databases"}, []string{
				parsed.EnvironmentOf("Deploy api"),
				parsed.EnvironmentOf("Deploy invoices"),
				parsed.EnvironmentOf("Deploy ${{ matrix.service }}"),
				parsed.EnvironmentOf("migrate (ledger)"),
			})
		})

		t.Run("a job whose environment name holds an expression gives no environment", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  deploy:
    strategy:
      matrix:
        env: [staging, production]
    environment: ${{ matrix.env }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  regional:
    environment:
      name: prod-${{ inputs.region }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy region
  staging:
    environment: staging
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy staging
`)

			require.Equal(t, []string{"", "", "staging"}, []string{
				parsed.EnvironmentOf("deploy (staging)"),
				parsed.EnvironmentOf("regional"),
				parsed.EnvironmentOf("staging"),
			})
		})

		t.Run("a job that names no environment, a map of an environment with no name, a job that calls a reusable workflow, and a name that matches no job give no environment", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  preview:
    environment:
      url: https://preview.example.com
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy preview
  release:
    uses: octo-org/workflows/.github/workflows/release.yml@v1
    with:
      environment: production
  staging:
    environment: staging
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy staging
`)

			require.Equal(t, []string{"", "", "", "", "", "staging"}, []string{
				parsed.EnvironmentOf("build"),
				parsed.EnvironmentOf("preview"),
				parsed.EnvironmentOf("release"),
				parsed.EnvironmentOf("release / Publish"),
				parsed.EnvironmentOf("Deploy production"),
				parsed.EnvironmentOf("staging"),
			})
		})

		t.Run("the first job in the order of the file whose pattern matches the full name gives the environment", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  rollout:
    name: Deploy ${{ inputs.target }}
    environment: staging
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  deploy-production:
    name: Deploy production
    environment: production
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy production
`)

			require.Equal(t, "staging", parsed.EnvironmentOf("Deploy production"))
		})
	})
}

type match struct {
	YAMLJob      pipeline.YAMLJob
	MatrixValues string
	Found        bool
}

func yamlJobOf(parsed workflow.Workflow, jobName string) match {
	yamlJob, matrixValues, found := parsed.YAMLJobOf(jobName)
	return match{YAMLJob: yamlJob, MatrixValues: matrixValues, Found: found}
}

func parse(t *testing.T, content string) workflow.Workflow {
	t.Helper()
	parsed, err := workflow.Parse([]byte(content))
	require.NoError(t, err)
	return parsed
}
