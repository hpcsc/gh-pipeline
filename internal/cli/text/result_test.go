//go:build unit

package text_test

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestWriteResult(t *testing.T) {
	commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
	pushed := time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC)

	t.Run("write", func(t *testing.T) {
		t.Run("is a blank line, then the status icon and the result, and the time from the first queued run to the end of the last job", func(t *testing.T) {
			examples := []struct {
				conclusions []string
				line        string
			}{
				{conclusions: []string{"success", "skipped"}, line: "✓ success  First queued run to last job: 14m 32s"},
				{conclusions: []string{"success", "failure"}, line: "✗ failure  First queued run to last job: 14m 32s"},
				{conclusions: []string{"success", "cancelled"}, line: "⊘ cancelled  First queued run to last job: 14m 32s"},
				{conclusions: []string{"skipped", "neutral"}, line: "– skipped  First queued run to last job: 14m 32s"},
			}
			for _, example := range examples {
				t.Run(example.line, func(t *testing.T) {
					var out bytes.Buffer
					built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
						{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: example.conclusions[0], CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)},
						{ID: 13, WorkflowName: "Lint", Status: "completed", Conclusion: example.conclusions[1], CreatedAt: pushed.Add(time.Second), EndedAt: pushed.Add(14*time.Minute + 32*time.Second)},
					}}

					err := text.WriteResult(&out, built, text.NoColors)

					require.NoError(t, err)
					require.Equal(t, "\n"+example.line+"\n", out.String())
				})
			}
		})

		t.Run("the time runs from the earliest creation of a run to the latest end of a run or a job at every depth, and the other runs on the SHA do not count", func(t *testing.T) {
			var out bytes.Buffer
			notify := pipeline.Run{ID: 19, WorkflowName: "Notify", Event: "workflow_run", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(13 * time.Minute), EndedAt: pushed.Add(14 * time.Minute),
				Jobs: []pipeline.Job{{ID: 5, Name: "slack", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(21*time.Minute + 7*time.Second)}}}
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute), EndedAt: pushed.Add(13 * time.Minute), Downstream: []pipeline.Run{notify}}
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(5 * time.Second), EndedAt: pushed.Add(6 * time.Minute), Downstream: []pipeline.Run{deploy}}
			lint := pipeline.Run{ID: 11, WorkflowName: "Lint", Event: "push", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(2 * time.Minute)}
			nightly := pipeline.Run{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "failure", CreatedAt: pushed.Add(-time.Hour), EndedAt: pushed.Add(time.Hour)}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, lint}, OtherRuns: []pipeline.Run{nightly}}

			err := text.WriteResult(&out, built, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "\n✓ success  First queued run to last job: 21m 07s\n", out.String())
		})

		t.Run("a pipeline with no result writes nothing", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"no run": {Commit: commit, OtherRuns: []pipeline.Run{
					{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "failure", CreatedAt: pushed, EndedAt: pushed.Add(time.Minute)},
				}},
				"a run in progress": {Commit: commit, Runs: []pipeline.Run{
					{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "failure", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)},
					{ID: 13, WorkflowName: "Lint", Status: "in_progress", CreatedAt: pushed},
				}},
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					var out bytes.Buffer

					err := text.WriteResult(&out, built, text.NoColors)

					require.NoError(t, err)
					require.Empty(t, out.String())
				})
			}
		})

		t.Run("with the terminal colors, the status icon and the result are in the color of the result", func(t *testing.T) {
			examples := []struct {
				conclusion string
				line       string
			}{
				{conclusion: "success", line: green + "✓" + reset + " " + green + "success" + reset + "  First queued run to last job: 6m 00s"},
				{conclusion: "failure", line: red + "✗" + reset + " " + red + "failure" + reset + "  First queued run to last job: 6m 00s"},
				{conclusion: "cancelled", line: gray + "⊘" + reset + " " + gray + "cancelled" + reset + "  First queued run to last job: 6m 00s"},
				{conclusion: "skipped", line: gray + "–" + reset + " " + gray + "skipped" + reset + "  First queued run to last job: 6m 00s"},
			}
			for _, example := range examples {
				t.Run(example.conclusion, func(t *testing.T) {
					var out bytes.Buffer
					built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
						{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: example.conclusion, CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)},
					}}

					err := text.WriteResult(&out, built, text.TerminalColors)

					require.NoError(t, err)
					require.Equal(t, "\n"+example.line+"\n", out.String())
				})
			}
		})

		t.Run("a writer that fails gives its error", func(t *testing.T) {
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
				{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)},
			}}

			err := text.WriteResult(closedPipe{}, built, text.NoColors)

			require.ErrorIs(t, err, io.ErrClosedPipe)
		})
	})
}
