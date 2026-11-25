//go:build unit

package pipeline_test

import (
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestPipeline(t *testing.T) {
	commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
	pushed := time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC)

	t.Run("new", func(t *testing.T) {
		t.Run("runs given in any order come out in the order of their creation times", func(t *testing.T) {
			ci := pipeline.Run{ID: 30, WorkflowName: "CI", CreatedAt: pushed}
			deploy := pipeline.Run{ID: 10, WorkflowName: "Deploy", CreatedAt: pushed.Add(6 * time.Minute)}
			notify := pipeline.Run{ID: 20, WorkflowName: "Notify", CreatedAt: pushed.Add(14 * time.Minute)}

			built := pipeline.New(commit, []pipeline.Run{notify, ci, deploy}, nil)

			require.Equal(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, deploy, notify}}, built)
		})

		t.Run("runs with the same creation time come out in the order of their IDs", func(t *testing.T) {
			ci := pipeline.Run{ID: 101, WorkflowName: "CI", CreatedAt: pushed}
			lint := pipeline.Run{ID: 102, WorkflowName: "Lint", CreatedAt: pushed}
			codeQL := pipeline.Run{ID: 103, WorkflowName: "CodeQL", CreatedAt: pushed}

			built := pipeline.New(commit, []pipeline.Run{codeQL, ci, lint}, nil)

			require.Equal(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, lint, codeQL}}, built)
		})
	})

}
