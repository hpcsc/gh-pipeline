//go:build unit

package workflow_test

import (
	"testing"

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
			require.Equal(t, workflow.Workflow{UpstreamWorkflows: []string{"Deploy", "CI"}}, parsed)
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
			require.Equal(t, workflow.Workflow{}, parsed)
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
			require.Equal(t, workflow.Workflow{UpstreamWorkflows: []string{"CI"}}, parsed)
		})

		t.Run("content that is not YAML is an error", func(t *testing.T) {
			_, err := workflow.Parse([]byte("on: [push\njobs: {"))

			require.Error(t, err)
		})
	})
}
