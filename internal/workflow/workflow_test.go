//go:build unit

package workflow_test

import (
	"slices"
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

	t.Run("uses", func(t *testing.T) {
		t.Run("a workflow gives the uses value of each caller job once, in the order of the file", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  release:
    uses: octo-org/workflows/.github/workflows/release.yml@v1
  deploy-staging:
    uses: ./.github/workflows/deploy.yml
    with:
      environment: staging
  deploy-production:
    uses: ./.github/workflows/deploy.yml
    with:
      environment: production
`)

			require.Equal(t, []string{"octo-org/workflows/.github/workflows/release.yml@v1", "./.github/workflows/deploy.yml"}, parsed.Uses())
		})

		t.Run("a workflow with no caller job gives no uses value", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
`)

			require.Empty(t, parsed.Uses())
		})
	})

	t.Run("environment of called job", func(t *testing.T) {
		t.Run("a called job whose reusable workflow names its environment gives that name", func(t *testing.T) {
			caller := parse(t, `
on: push
jobs:
  deploy:
    uses: ./.github/workflows/deploy.yml
`)
			reusable := parse(t, `
on: workflow_call
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  roll-out:
    name: Roll out
    environment:
      name: Production
      url: https://example.com
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			reusableWorkflows := map[string]workflow.Workflow{"./.github/workflows/deploy.yml": reusable}

			require.Equal(t, []string{"Production", ""}, []string{
				caller.EnvironmentOfCalledJob("deploy / Roll out", reusableWorkflows),
				caller.EnvironmentOfCalledJob("deploy / build", reusableWorkflows),
			})
		})

		t.Run("a called job whose environment is an input gives the value that the caller job sends for it, with no regard to case and to the spaces inside the braces", func(t *testing.T) {
			caller := parse(t, `
on: push
jobs:
  deploy-staging:
    uses: ./.github/workflows/deploy.yml
    with:
      Environment: staging
      region: eu-west-1
      database: ledger
`)
			reusable := parse(t, `
on:
  workflow_call:
    inputs:
      environment:
        type: string
      region:
        type: string
      database:
        type: string
jobs:
  deploy:
    environment: ${{ inputs.ENVIRONMENT }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  notify:
    environment: ${{inputs.region}}
    runs-on: ubuntu-latest
    steps:
      - run: ./notify
  migrate:
    environment:
      name: ${{   Inputs.Database   }}
    runs-on: ubuntu-latest
    steps:
      - run: ./migrate
`)
			reusableWorkflows := map[string]workflow.Workflow{"./.github/workflows/deploy.yml": reusable}

			require.Equal(t, []string{"staging", "eu-west-1", "ledger"}, []string{
				caller.EnvironmentOfCalledJob("deploy-staging / deploy", reusableWorkflows),
				caller.EnvironmentOfCalledJob("deploy-staging / notify", reusableWorkflows),
				caller.EnvironmentOfCalledJob("deploy-staging / migrate", reusableWorkflows),
			})
		})

		t.Run("a with value that holds an expression, an input that the caller job does not send, and an environment with any other expression give no environment", func(t *testing.T) {
			caller := parse(t, `
on: push
jobs:
  deploy:
    uses: ./.github/workflows/deploy.yml
    with:
      environment: ${{ github.ref_name }}
      region: eu-west-1
`)
			reusable := parse(t, `
on:
  workflow_call:
    inputs:
      environment:
        type: string
      region:
        type: string
      database:
        type: string
        default: ledger
jobs:
  deploy:
    environment: ${{ inputs.environment }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  migrate:
    environment: ${{ inputs.database }}
    runs-on: ubuntu-latest
    steps:
      - run: ./migrate
  regional:
    environment: prod-${{ inputs.region }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy region
  fallback:
    environment: ${{ inputs.region || 'staging' }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy fallback
  notify:
    environment: ${{ inputs.region }}
    runs-on: ubuntu-latest
    steps:
      - run: ./notify
`)
			reusableWorkflows := map[string]workflow.Workflow{"./.github/workflows/deploy.yml": reusable}

			require.Equal(t, []string{"", "", "", "", "eu-west-1"}, []string{
				caller.EnvironmentOfCalledJob("deploy / deploy", reusableWorkflows),
				caller.EnvironmentOfCalledJob("deploy / migrate", reusableWorkflows),
				caller.EnvironmentOfCalledJob("deploy / regional", reusableWorkflows),
				caller.EnvironmentOfCalledJob("deploy / fallback", reusableWorkflows),
				caller.EnvironmentOfCalledJob("deploy / notify", reusableWorkflows),
			})
		})

		t.Run("a job of a matrix of the reusable workflow gets the environment of its YAML job", func(t *testing.T) {
			caller := parse(t, `
on: push
jobs:
  release:
    uses: ./.github/workflows/release.yml
    with:
      environment: production
`)
			reusable := parse(t, `
on: workflow_call
jobs:
  deploy:
    name: Deploy ${{ matrix.service }}
    strategy:
      matrix:
        service: [api, web]
    environment: ${{ inputs.environment }}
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
			reusableWorkflows := map[string]workflow.Workflow{"./.github/workflows/release.yml": reusable}

			require.Equal(t, []string{"production", "databases"}, []string{
				caller.EnvironmentOfCalledJob("release / Deploy web", reusableWorkflows),
				caller.EnvironmentOfCalledJob("release / migrate (ledger)", reusableWorkflows),
			})
		})

		t.Run("a skipped caller job, named with its name alone, gets the environment of the first job of the reusable workflow in the order of the file that gives one", func(t *testing.T) {
			caller := parse(t, `
on: push
jobs:
  deploy-staging:
    name: Deploy to staging
    uses: ./.github/workflows/deploy.yml
    with:
      environment: staging
`)
			reusable := parse(t, `
on: workflow_call
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  rollout:
    environment: ${{ inputs.environment }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  deploy:
    environment: production
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy production
`)
			reusableWorkflows := map[string]workflow.Workflow{"./.github/workflows/deploy.yml": reusable}

			require.Equal(t, "staging", caller.EnvironmentOfCalledJob("Deploy to staging", reusableWorkflows))
		})

		t.Run("a job of a matrix caller job gets the environment that its caller job sends", func(t *testing.T) {
			caller := parse(t, `
on: push
jobs:
  deploy:
    strategy:
      matrix:
        region: [eu, us]
    uses: ./.github/workflows/deploy.yml
    with:
      environment: production
  preview:
    name: Preview ${{ matrix.region }}
    strategy:
      matrix:
        region: [eu, us]
    uses: ./.github/workflows/deploy.yml
    with:
      environment: preview
`)
			reusable := parse(t, `
on: workflow_call
jobs:
  roll-out:
    environment: ${{ inputs.environment }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			reusableWorkflows := map[string]workflow.Workflow{"./.github/workflows/deploy.yml": reusable}

			require.Equal(t, []string{"production", "preview"}, []string{
				caller.EnvironmentOfCalledJob("deploy (us) / roll-out", reusableWorkflows),
				caller.EnvironmentOfCalledJob("Preview eu / roll-out", reusableWorkflows),
			})
		})

		t.Run("a called job that calls another reusable workflow, a called name that matches no job of the reusable workflow, a job whose reusable workflow is not given, and a job that is not a job of a caller job give no environment", func(t *testing.T) {
			caller := parse(t, `
on: push
jobs:
  build:
    environment: build
    runs-on: ubuntu-latest
    steps:
      - run: make
  release:
    uses: ./.github/workflows/release.yml
    with:
      environment: production
  publish:
    uses: octo-org/workflows/.github/workflows/publish.yml@v1
    with:
      environment: production
`)
			release := parse(t, `
on: workflow_call
jobs:
  package:
    uses: ./.github/workflows/package.yml
    with:
      environment: production
  sign:
    environment: signing
    runs-on: ubuntu-latest
    steps:
      - run: ./sign
`)
			pkg := parse(t, `
on: workflow_call
jobs:
  upload:
    environment: ${{ inputs.environment }}
    runs-on: ubuntu-latest
    steps:
      - run: ./upload
`)
			reusableWorkflows := map[string]workflow.Workflow{
				"./.github/workflows/release.yml": release,
				"./.github/workflows/package.yml": pkg,
			}

			require.Equal(t, []string{"", "", "", "", "", "signing"}, []string{
				caller.EnvironmentOfCalledJob("release / package / upload", reusableWorkflows),
				caller.EnvironmentOfCalledJob("release / package", reusableWorkflows),
				caller.EnvironmentOfCalledJob("release / verify", reusableWorkflows),
				caller.EnvironmentOfCalledJob("publish / upload", reusableWorkflows),
				caller.EnvironmentOfCalledJob("build", reusableWorkflows),
				caller.EnvironmentOfCalledJob("release / sign", reusableWorkflows),
			})
		})
	})

	t.Run("concurrency group", func(t *testing.T) {
		t.Run("a key that is a name alone and a key with a group give that name", func(t *testing.T) {
			alone := parse(t, `
on: push
concurrency: deploy-production
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			withGroup := parse(t, `
on: push
concurrency:
  group: deploy-production
  cancel-in-progress: true
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			push := pipeline.Run{Event: "push"}

			require.Equal(t, []*pipeline.ConcurrencyGroup{{Name: "deploy-production"}, {Name: "deploy-production"}}, []*pipeline.ConcurrencyGroup{
				alone.ConcurrencyGroupOf(push, "octo-org/shop", "4f1c2a9e"),
				withGroup.ConcurrencyGroupOf(push, "octo-org/shop", "4f1c2a9e"),
			})
		})

		t.Run("each expression that names a known value of the run takes that value, the text around it stays, and the workflow is the name in the file, not the name of the run", func(t *testing.T) {
			parsed := parse(t, `
name: Deploy
run-name: Release 1.4 by ${{ github.actor }}
on: push
concurrency:
  group: ${{ github.workflow }} by ${{ github.actor }} for ${{ github.event_name }}, run ${{ github.run_id }}/${{ github.run_attempt }} of ${{ github.repository }} (${{ github.repository_owner }}) at ${{ github.sha }}
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			run := pipeline.Run{ID: 9120, WorkflowName: "Release 1.4 by octocat", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Actor: "octocat", Attempt: 2}

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: "Deploy by octocat for push, run 9120/2 of octo-org/shop (octo-org) at 4f1c2a9e"}, parsed.ConcurrencyGroupOf(run, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("the workflow of a file with no name is the path of the file", func(t *testing.T) {
			run := pipeline.Run{WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push"}

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: ".github/workflows/deploy.yml"}, withConcurrencyKey(t, "${{ github.workflow }}").ConcurrencyGroupOf(run, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("the SHA is the head SHA of a push run and of a manual run, and unknown for a run of any other event", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "deploy-${{ github.sha }}")

			require.Equal(t, []*pipeline.ConcurrencyGroup{
				{Name: "deploy-4f1c2a9e"},
				{Name: "deploy-4f1c2a9e"},
				{Unknown: "github.sha"},
				{Unknown: "github.sha"},
			}, []*pipeline.ConcurrencyGroup{
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "workflow_dispatch"}, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "pull_request"}, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "schedule"}, "octo-org/shop", "4f1c2a9e"),
			})
		})

		t.Run("for a run that is not of a pull request the head and the base ref are empty and the number of a pull request is null, for a run that is not manual each input is null, and a null shows as an empty text", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "a${{ github.head_ref }}b${{ github.base_ref }}c${{ github.event.pull_request.number }}d${{ github.event.number }}e${{ inputs.environment }}f")

			require.Equal(t, []*pipeline.ConcurrencyGroup{{Name: "abcdef"}, {Name: "abcdef"}}, []*pipeline.ConcurrencyGroup{
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "workflow_run"}, "octo-org/shop", "4f1c2a9e"),
			})
		})

		t.Run("for a run of a review of a pull request the head and the base ref are empty", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "a${{ github.head_ref }}b${{ github.base_ref }}c")

			require.Equal(t, []*pipeline.ConcurrencyGroup{{Name: "abc"}, {Name: "abc"}}, []*pipeline.ConcurrencyGroup{
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "pull_request_review"}, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "pull_request_review_comment"}, "octo-org/shop", "4f1c2a9e"),
			})
		})

		t.Run("for a run of a push, a manual run, a scheduled run and a run that another run started, the ref is refs/heads/ and the head branch, the ref name is the head branch and the ref type is branch", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "deploy-${{ github.ref }}|${{ github.ref_name }}|${{ github.ref_type }}")

			require.Equal(t, []*pipeline.ConcurrencyGroup{
				{Name: "deploy-refs/heads/main|main|branch"},
				{Name: "deploy-refs/heads/release/1.2|release/1.2|branch"},
				{Name: "deploy-refs/heads/trunk|trunk|branch"},
				{Name: "deploy-refs/heads/dev|dev|branch"},
			}, []*pipeline.ConcurrencyGroup{
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push", HeadBranch: "main"}, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "workflow_dispatch", HeadBranch: "release/1.2"}, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "schedule", HeadBranch: "trunk"}, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "workflow_run", HeadBranch: "dev"}, "octo-org/shop", "4f1c2a9e"),
			})
		})

		t.Run("a push run of a file whose push trigger names tags or tags-ignore and no branches or branches-ignore has the ref refs/tags/ and the head branch and the ref type tag, and a push trigger that also names branches or branches-ignore or that names neither, and a manual run, give refs/heads/", func(t *testing.T) {
			withTrigger := func(trigger string) workflow.Workflow {
				return parse(t, `
on:
`+trigger+`  workflow_dispatch:
concurrency: 'deploy-${{ github.ref }}|${{ github.ref_name }}|${{ github.ref_type }}'
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			}
			tags := withTrigger("  push:\n    tags: ['v*']\n")
			tagsIgnore := withTrigger("  push:\n    tags-ignore: ['*-rc*']\n")
			tagsAndBranches := withTrigger("  push:\n    branches: [main]\n    tags: ['v*']\n")
			tagsAndBranchesIgnore := withTrigger("  push:\n    branches-ignore: ['dependabot/**']\n    tags: ['v*']\n")
			paths := withTrigger("  push:\n    paths: ['src/**']\n")
			tagPush := pipeline.Run{Event: "push", HeadBranch: "v1.4.0"}

			require.Equal(t, []*pipeline.ConcurrencyGroup{
				{Name: "deploy-refs/tags/v1.4.0|v1.4.0|tag"},
				{Name: "deploy-refs/tags/v1.4.0|v1.4.0|tag"},
				{Name: "deploy-refs/heads/v1.4.0|v1.4.0|branch"},
				{Name: "deploy-refs/heads/v1.4.0|v1.4.0|branch"},
				{Name: "deploy-refs/heads/v1.4.0|v1.4.0|branch"},
				{Name: "deploy-refs/heads/v1.4.0|v1.4.0|branch"},
			}, []*pipeline.ConcurrencyGroup{
				tags.ConcurrencyGroupOf(tagPush, "octo-org/shop", "4f1c2a9e"),
				tagsIgnore.ConcurrencyGroupOf(tagPush, "octo-org/shop", "4f1c2a9e"),
				tagsAndBranches.ConcurrencyGroupOf(tagPush, "octo-org/shop", "4f1c2a9e"),
				tagsAndBranchesIgnore.ConcurrencyGroupOf(tagPush, "octo-org/shop", "4f1c2a9e"),
				paths.ConcurrencyGroupOf(tagPush, "octo-org/shop", "4f1c2a9e"),
				tags.ConcurrencyGroupOf(pipeline.Run{Event: "workflow_dispatch", HeadBranch: "v1.4.0"}, "octo-org/shop", "4f1c2a9e"),
			})
		})

		t.Run("for a run of a pull request or of pull_request_target, the head ref is the head branch, and the ref, the ref name, the ref type and the base ref stay unknown", func(t *testing.T) {
			keys := []string{"deploy-${{ github.head_ref }}", "deploy-${{ github.ref }}", "deploy-${{ github.ref_name }}", "deploy-${{ github.ref_type }}", "deploy-${{ github.base_ref }}"}
			var groups []*pipeline.ConcurrencyGroup
			for _, run := range []pipeline.Run{{Event: "pull_request", HeadBranch: "feature/retry"}, {Event: "pull_request_target", HeadBranch: "fix/role-override"}} {
				for _, key := range keys {
					groups = append(groups, withConcurrencyKey(t, key).ConcurrencyGroupOf(run, "octo-org/shop", "4f1c2a9e"))
				}
			}

			require.Equal(t, []*pipeline.ConcurrencyGroup{
				{Name: "deploy-feature/retry"}, {Unknown: "github.ref"}, {Unknown: "github.ref_name"}, {Unknown: "github.ref_type"}, {Unknown: "github.base_ref"},
				{Name: "deploy-fix/role-override"}, {Unknown: "github.ref"}, {Unknown: "github.ref_name"}, {Unknown: "github.ref_type"}, {Unknown: "github.base_ref"},
			}, groups)
		})

		t.Run("the ref, the ref name and the ref type stay unknown for a run of any other event and for a run with no head branch, and so does the head ref of a pull request run with no head branch", func(t *testing.T) {
			runs := []pipeline.Run{
				{Event: "merge_group", HeadBranch: "gh-readonly-queue/main/pr-12"},
				{Event: "release", HeadBranch: "v1.4.0"},
				{Event: "pull_request_review", HeadBranch: "feature/retry"},
				{Event: "push"},
				{Event: "workflow_run"},
			}
			var groups []*pipeline.ConcurrencyGroup
			for _, run := range runs {
				for _, key := range []string{"deploy-${{ github.ref }}", "deploy-${{ github.ref_name }}", "deploy-${{ github.ref_type }}"} {
					groups = append(groups, withConcurrencyKey(t, key).ConcurrencyGroupOf(run, "octo-org/shop", "4f1c2a9e"))
				}
			}
			groups = append(groups, withConcurrencyKey(t, "deploy-${{ github.head_ref }}").ConcurrencyGroupOf(pipeline.Run{Event: "pull_request"}, "octo-org/shop", "4f1c2a9e"))

			require.Equal(t, slices.Concat(
				slices.Repeat([]*pipeline.ConcurrencyGroup{{Unknown: "github.ref"}, {Unknown: "github.ref_name"}, {Unknown: "github.ref_type"}}, len(runs)),
				[]*pipeline.ConcurrencyGroup{{Unknown: "github.head_ref"}},
			), groups)
		})

		t.Run("a key of the workflow and of the head ref or the ref names a pull request run by its head branch and a push run by its ref", func(t *testing.T) {
			parsed := parse(t, `
name: CI
on: [push, pull_request]
concurrency:
  group: ${{ github.workflow }}-${{ github.head_ref || github.ref }}
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - run: make test
`)

			require.Equal(t, []*pipeline.ConcurrencyGroup{{Name: "CI-feature/retry"}, {Name: "CI-refs/heads/main"}}, []*pipeline.ConcurrencyGroup{
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "pull_request", HeadBranch: "feature/retry"}, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push", HeadBranch: "main"}, "octo-org/shop", "4f1c2a9e"),
			})
		})

		t.Run("any other value is unknown, and gives a group with no name that names the value", func(t *testing.T) {
			keys := []struct {
				key   string
				event string
			}{
				{"${{ github.event.pull_request.number }}", "pull_request"},
				{"${{ github.event.number }}", "pull_request_target"},
				{"${{ github.event.pull_request.number }}", "pull_request_review"},
				{"${{ github.event.number }}", "pull_request_review_comment"},
				{"${{ inputs.environment }}", "workflow_dispatch"},
				{"${{ inputs.environment }}", "workflow_call"},
				{"${{ inputs }}", "push"},
				{"${{ vars.REGION }}", "push"},
				{"${{ secrets.TOKEN }}", "push"},
				{"${{ github.event.head_commit.id }}", "push"},
				{"${{ github.job }}", "push"},
			}
			var groups []*pipeline.ConcurrencyGroup
			for _, k := range keys {
				groups = append(groups, withConcurrencyKey(t, k.key).ConcurrencyGroupOf(pipeline.Run{Event: k.event}, "octo-org/shop", "4f1c2a9e"))
			}

			require.Equal(t, []*pipeline.ConcurrencyGroup{
				{Unknown: "github.event.pull_request.number"},
				{Unknown: "github.event.number"},
				{Unknown: "github.event.pull_request.number"},
				{Unknown: "github.event.number"},
				{Unknown: "inputs.environment"},
				{Unknown: "inputs.environment"},
				{Unknown: "inputs"},
				{Unknown: "vars.region"},
				{Unknown: "secrets.token"},
				{Unknown: "github.event.head_commit.id"},
				{Unknown: "github.job"},
			}, groups)
		})

		t.Run("the group names the first unknown value in the order of the key", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "${{ github.actor }}-${{ github.ref }}-${{ vars.REGION }}")

			require.Equal(t, &pipeline.ConcurrencyGroup{Unknown: "github.ref"}, parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push", Actor: "octocat"}, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("the literals give a text in single quotes with two quotes for one quote, a number as GitHub writes it, true, false and null", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "${{ 'it''s' }}|${{ 42 }}|${{ 1.50 }}|${{ -2 }}|${{ 1e20 }}|${{ 0.00001 }}|${{ 1.23456789012345678 }}|${{ true }}|${{ false }}|${{ null }}|")

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: "it's|42|1.5|-2|1E+20|1E-05|1.23456789012346|true|false||"}, parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("or gives its first operand that is not false, an empty text, 0 or null, else its last, and and gives its first operand that is one of these, else its last", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "${{ false || '' || 0 || null || 'fallback' }}|${{ 'first' || 'second' }}|${{ 2 || 'other' }}|${{ false || 0 }}|${{ 'a' && 0 && 'c' }}|${{ 'a' && null }}|${{ 'a' && 'b' }}")

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: "fallback|first|2|0|0||b"}, parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("not gives the negation of its operand, and brackets group", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "${{ !'' }}|${{ !'a' }}|${{ !true && false }}|${{ !(true && false) }}|${{ (false || 'x') && 'y' }}")

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: "true|false|false|true|y"}, parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("the key of Python CI of PostHog gives Python CI-scheduled for a scheduled run, and Python CI-refs/heads/master for a push on master, as GitHub names it", func(t *testing.T) {
			parsed := parse(t, `
name: Python CI
on:
  push:
    branches: [master]
  pull_request:
  schedule:
    - cron: '0 3 * * *'
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name == 'schedule' && 'scheduled' || github.head_ref || github.ref }}
  cancel-in-progress: true
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - run: pytest
`)

			require.Equal(t, []*pipeline.ConcurrencyGroup{{Name: "Python CI-scheduled"}, {Name: "Python CI-refs/heads/master"}}, []*pipeline.ConcurrencyGroup{
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "schedule", HeadBranch: "master"}, "PostHog/posthog", "e5807248"),
				parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push", HeadBranch: "master"}, "PostHog/posthog", "e5807248"),
			})
		})

		t.Run("equal and not equal compare two texts with no regard to case, and values of other types as numbers", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "${{ 'Deploy' == 'DEPLOY' }}|${{ 'deploy' != 'DEPLOY' }}|${{ 'deploy' == 'release' }}|${{ 'deploy' != 'release' }}|${{ '1.0' == 1 }}|${{ ' 2 ' == 2 }}|${{ '' == 0 }}|${{ null == 0 }}|${{ null == false }}|${{ true == 1 }}|${{ true == '1' }}|${{ false == 1 }}|${{ 'abc' == 0 }}|${{ 'abc' != 0 }}|${{ 1 != 1 }}|${{ 1 != 2 }}")

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: "true|false|false|true|true|true|true|true|true|true|true|false|false|true|false|true"}, parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("less and greater compare two texts with no regard to case, values of other types as numbers, and a text that is no number with nothing", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "${{ 'b' > 'A' }}|${{ 'B' < 'a' }}|${{ '10' < '9' }}|${{ '10' < 9 }}|${{ 1 < 1 }}|${{ 1 <= 1 }}|${{ 2 <= 1 }}|${{ 1 > 1 }}|${{ 1 >= 1 }}|${{ 1 >= 2 }}|${{ 'abc' < 1 }}|${{ 'abc' >= 1 }}|${{ 1 > 'abc' }}")

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: "true|false|true|false|false|true|false|false|true|false|false|false|false"}, parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("format puts each argument in its place, with two braces for one brace, and contains, startsWith and endsWith look for a text with no regard to case", func(t *testing.T) {
			parsed := withConcurrencyKey(t, "${{ format('{1}-{0}-{1}', github.event_name, 'deploy') }}|${{ format('{{0}} {0}}}', 1.5) }}|${{ Format('{0}', null) }}|${{ contains('Deploy Production', 'PRODUCTION') }}|${{ contains('deploy', 'release') }}|${{ startsWith('refs/heads/main', 'REFS/') }}|${{ startswith('refs/heads/main', 'heads') }}|${{ endsWith('deploy.yml', '.YML') }}|${{ ENDSWITH('deploy.yml', 'deploy') }}|${{ contains(github.event_name, 'us') }}|${{ format('{10}{9}', 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10) }}")

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: "deploy-push-deploy|{0} 1.5}||true|false|true|false|true|false|true|109"}, parsed.ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("any other function, a format with a brace that is not closed or a place with no argument, and a function with the wrong count of arguments give no name", func(t *testing.T) {
			keys := []string{
				"deploy-${{ fromJSON('{}') }}",
				"deploy-${{ toJSON(github.ref) }}",
				"deploy-${{ join(github.event.commits, ',') }}",
				"deploy-${{ hashFiles('go.sum') }}",
				"deploy-${{ format('{0') }}",
				"deploy-${{ format('{0}}', 'a') }}",
				"deploy-${{ format('{1}', 'a') }}",
				"deploy-${{ format('{a}', 'a') }}",
				"deploy-${{ format('{-1}', 'a') }}",
				"deploy-${{ format('a}', 'a') }}",
				"deploy-${{ format() }}",
				"deploy-${{ contains('a') }}",
				"deploy-${{ startsWith('a', 'b', 'c') }}",
			}
			var groups []*pipeline.ConcurrencyGroup
			for _, key := range keys {
				groups = append(groups, withConcurrencyKey(t, key).ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"))
			}

			require.Equal(t, slices.Repeat([]*pipeline.ConcurrencyGroup{{}}, len(keys)), groups)
		})

		t.Run("an unknown value that the evaluation does not reach gives no unknown, and one that it reaches names the group", func(t *testing.T) {
			keys := []string{
				"${{ github.event.pull_request.number || github.run_id }}",
				"${{ github.event_name == 'workflow_dispatch' && inputs.environment || 'production' }}",
				"${{ 'deploy' || github.ref }}",
				"${{ github.event_name == 'push' && vars.REGION || 'eu' }}",
				"${{ github.ref == 'refs/heads/main' }}",
				"${{ 'main' != github.ref_name }}",
				"${{ !vars.ENABLED }}",
				"${{ format('{0}-{1}', 'deploy', github.ref) }}",
				"${{ fromJSON(vars.ENVIRONMENTS) }}",
			}
			var groups []*pipeline.ConcurrencyGroup
			for _, key := range keys {
				groups = append(groups, withConcurrencyKey(t, key).ConcurrencyGroupOf(pipeline.Run{ID: 9120, Event: "push"}, "octo-org/shop", "4f1c2a9e"))
			}

			require.Equal(t, []*pipeline.ConcurrencyGroup{
				{Name: "9120"},
				{Name: "production"},
				{Name: "deploy"},
				{Unknown: "vars.region"},
				{Unknown: "github.ref"},
				{Unknown: "github.ref_name"},
				{Unknown: "vars.enabled"},
				{Unknown: "github.ref"},
				{},
			}, groups)
		})

		t.Run("an index of a text names a property as a dot does, and a property of a value that is not a value of the run gives no name", func(t *testing.T) {
			keys := []string{
				"${{ github['EVENT_NAME'] }}-${{ github.event['pull_request'].number }}-${{ inputs[format('{0}', 'environment')] }}",
				"${{ github[vars.KEY] }}",
				"${{ github[vars.KEY].name }}",
				"${{ github[vars.KEY]['name'] }}",
				"${{ vars[github.ref] }}",
				"deploy-${{ format('{0}', 'deploy').length }}",
				"deploy-${{ format('{0}', 'deploy')['length'] }}",
				"deploy-${{ github.event.commits.*.id }}",
				"deploy-${{ github.event.commits.* }}",
			}
			var groups []*pipeline.ConcurrencyGroup
			for _, key := range keys {
				groups = append(groups, withConcurrencyKey(t, key).ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"))
			}

			require.Equal(t, []*pipeline.ConcurrencyGroup{
				{Name: "push--"},
				{Unknown: "vars.key"},
				{Unknown: "vars.key"},
				{Unknown: "vars.key"},
				{Unknown: "github.ref"},
				{},
				{},
				{},
				{},
			}, groups)
		})

		t.Run("a key longer than 1,000 bytes and an evaluation that makes a text longer than 1,000 bytes give no name, and a key or a text of 1,000 bytes gives a name", func(t *testing.T) {
			hundred := strings.Repeat("a", 100)
			tenPlaces := strings.Repeat("{0}", 10)
			doubled := "'" + hundred + "'"
			for range 10 {
				doubled = "format('{0}{0}', " + doubled + ")"
			}
			keys := []string{
				"${{ format('" + tenPlaces + "', '" + hundred + "') }}",
				"${{ format('b" + tenPlaces + "', '" + hundred + "') }}",
				"${{ contains(format('b" + tenPlaces + "', '" + hundred + "'), 'b') }}",
				"b${{ format('" + tenPlaces + "', '" + hundred + "') }}",
				"${{ format('" + tenPlaces + "', '" + hundred + "') }}b",
				"${{ " + doubled + " }}",
				strings.Repeat("${{ '' }}", 111) + "a",
				strings.Repeat("${{ '' }}", 111) + "ab",
			}
			var groups []*pipeline.ConcurrencyGroup
			for _, key := range keys {
				groups = append(groups, withConcurrencyKey(t, key).ConcurrencyGroupOf(pipeline.Run{Event: "push"}, "octo-org/shop", "4f1c2a9e"))
			}

			require.Equal(t, []*pipeline.ConcurrencyGroup{{Name: strings.Repeat("a", 1000)}, {}, {}, {}, {}, {}, {Name: "a"}, {}}, groups)
		})

		t.Run("a key that is not an expression that actionlint parses gives no name", func(t *testing.T) {
			keys := []string{
				"deploy-${{ github.actor == }}",
				"deploy-${{ 'deploy }}",
				"deploy-${{ github.actor",
				"deploy-${{ github.actor github.actor }}",
			}
			var groups []*pipeline.ConcurrencyGroup
			for _, key := range keys {
				groups = append(groups, withConcurrencyKey(t, key).ConcurrencyGroupOf(pipeline.Run{Event: "push", Actor: "octocat"}, "octo-org/shop", "4f1c2a9e"))
			}

			require.Equal(t, []*pipeline.ConcurrencyGroup{{}, {}, {}, {}}, groups)
		})

		t.Run("a file with no workflow-level key, a key with no group, and a key of a job alone give a run no group", func(t *testing.T) {
			noKey := parse(t, `
on: push
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			noGroup := parse(t, `
on: push
concurrency:
  cancel-in-progress: true
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			jobKey := parse(t, `
on: push
jobs:
  deploy:
    concurrency: deploy-production
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			push := pipeline.Run{Event: "push"}

			require.Equal(t, []*pipeline.ConcurrencyGroup{nil, nil, nil}, []*pipeline.ConcurrencyGroup{
				noKey.ConcurrencyGroupOf(push, "octo-org/shop", "4f1c2a9e"),
				noGroup.ConcurrencyGroupOf(push, "octo-org/shop", "4f1c2a9e"),
				jobKey.ConcurrencyGroupOf(push, "octo-org/shop", "4f1c2a9e"),
			})
		})
	})

	t.Run("concurrency group of job", func(t *testing.T) {
		t.Run("a job gives the group of the key of the YAML job that its name matches, also a job of a matrix and the raw name of a skipped job of a matrix", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    concurrency: build-cache
    steps:
      - run: make
  rollout:
    name: Deploy ${{ matrix.service }}
    strategy:
      matrix:
        service: [api, invoices]
    concurrency:
      group: deploy-production
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  migrate:
    strategy:
      matrix:
        database: [orders, ledger]
    concurrency: migrations
    runs-on: ubuntu-latest
    steps:
      - run: ./migrate
`)
			run := pipeline.Run{Event: "push"}

			require.Equal(t, []*pipeline.ConcurrencyGroup{
				{Name: "build-cache"},
				{Name: "deploy-production"},
				{Name: "deploy-production"},
				{Name: "migrations"},
			}, []*pipeline.ConcurrencyGroup{
				parsed.ConcurrencyGroupOfJob("build", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("Deploy invoices", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("Deploy ${{ matrix.service }}", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("migrate (ledger)", run, "octo-org/shop", "4f1c2a9e"),
			})
		})

		t.Run("the job of a job-level key is the key of its YAML job, and every other value is the value of the run, with the operators and the functions", func(t *testing.T) {
			parsed := parse(t, `
name: Deploy
on: push
jobs:
  rollout:
    name: Roll out
    concurrency: ${{ github.job }} of ${{ github.workflow }} by ${{ github.actor }} for ${{ github.event_name == 'push' && format('{0}-{1}', github.run_id, github.sha) || 'manual' }}${{ inputs.environment }}
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
			run := pipeline.Run{ID: 9120, WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Actor: "octocat"}

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: "rollout of Deploy by octocat for 9120-4f1c2a9e"}, parsed.ConcurrencyGroupOfJob("Roll out", run, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("a job-level key of a push run of a file whose push trigger names only tags gets the ref refs/tags/ and the ref type tag, as a workflow-level key does", func(t *testing.T) {
			parsed := parse(t, `
on:
  push:
    tags: ['v*']
jobs:
  publish:
    concurrency: 'release-${{ github.ref }}|${{ github.ref_type }}'
    runs-on: ubuntu-latest
    steps:
      - run: ./publish
`)

			require.Equal(t, &pipeline.ConcurrencyGroup{Name: "release-refs/tags/v1.4.0|tag"}, parsed.ConcurrencyGroupOfJob("publish", pipeline.Run{Event: "push", HeadBranch: "v1.4.0"}, "octo-org/shop", "4f1c2a9e"))
		})

		t.Run("a key that names the matrix, the needs or the strategy gives a group with no name that names that value", func(t *testing.T) {
			parsed := parse(t, `
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  deploy:
    needs: build
    strategy:
      matrix:
        region: [eu, us]
    runs-on: ubuntu-latest
    concurrency: deploy-${{ matrix.region }}
    steps:
      - run: ./deploy
  migrate:
    needs: build
    runs-on: ubuntu-latest
    concurrency: migrate-${{ needs.build.outputs.database }}
    steps:
      - run: ./migrate
  test:
    strategy:
      matrix:
        shard: [1, 2]
    runs-on: ubuntu-latest
    concurrency: test-${{ strategy.job-index }}
    steps:
      - run: make test
`)
			run := pipeline.Run{Event: "push"}

			require.Equal(t, []*pipeline.ConcurrencyGroup{
				{Unknown: "matrix.region"},
				{Unknown: "needs.build.outputs.database"},
				{Unknown: "strategy.job-index"},
			}, []*pipeline.ConcurrencyGroup{
				parsed.ConcurrencyGroupOfJob("deploy (eu)", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("migrate", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("test (2)", run, "octo-org/shop", "4f1c2a9e"),
			})
		})

		t.Run("a caller job named alone gets the group of its key, and a job of a reusable workflow, a job whose name matches no YAML job, and a YAML job with no key or with a key with no group get no group, whatever the workflow-level key says", func(t *testing.T) {
			parsed := parse(t, `
on: push
concurrency: whole-workflow
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  release:
    uses: ./.github/workflows/release.yml
  deploy:
    uses: ./.github/workflows/deploy.yml
    concurrency: deploy-production
  lint:
    runs-on: ubuntu-latest
    concurrency:
      cancel-in-progress: true
    steps:
      - run: make lint
`)
			run := pipeline.Run{Event: "push"}

			require.Equal(t, []*pipeline.ConcurrencyGroup{{Name: "deploy-production"}, nil, nil, nil, nil, nil}, []*pipeline.ConcurrencyGroup{
				parsed.ConcurrencyGroupOfJob("deploy", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("deploy / Roll out", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("build", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("release / Publish", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("lint", run, "octo-org/shop", "4f1c2a9e"),
				parsed.ConcurrencyGroupOfJob("Format", run, "octo-org/shop", "4f1c2a9e"),
			})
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

func withConcurrencyKey(t *testing.T, group string) workflow.Workflow {
	t.Helper()
	return parse(t, `
on: push
concurrency:
  group: >-
    `+group+`
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
`)
}
