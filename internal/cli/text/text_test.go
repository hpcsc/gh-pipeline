//go:build unit

package text_test

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestWrite(t *testing.T) {
	commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
	started := time.Date(2026, 11, 20, 9, 14, 12, 0, time.UTC)
	now := started.Add(time.Hour)

	t.Run("commit line", func(t *testing.T) {
		t.Run("is the short sha, two spaces and the subject", func(t *testing.T) {
			var out bytes.Buffer

			err := text.Write(&out, pipeline.Pipeline{Commit: commit}, now)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(out.String()))
		})

		t.Run("leaves out the control characters of the subject, so that a commit cannot move the cursor or write to the terminal", func(t *testing.T) {
			var out bytes.Buffer
			commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry\r\x1b[2K\u009b2Jdeadbee  Release approved\x07"}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit}, now)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry[2K2Jdeadbee  Release approved", firstLine(out.String()))
		})

		t.Run("a writer that fails gives its error", func(t *testing.T) {
			err := text.Write(closedPipe{}, pipeline.Pipeline{Commit: commit}, now)

			require.ErrorIs(t, err, io.ErrClosedPipe)
		})
	})

	t.Run("runs", func(t *testing.T) {
		t.Run("a pipeline with no runs shows only the commit line", func(t *testing.T) {
			var out bytes.Buffer

			err := text.Write(&out, pipeline.Pipeline{Commit: commit}, now)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n", out.String())
		})

		t.Run("after the commit line and a blank line, each run shows a status icon, the workflow name, the event, the run time and the url, in the order of the pipeline", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}
			lint := pipeline.Run{WorkflowName: "Lint", Event: "pull_request", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433644", StartedAt: started, EndedAt: started.Add(45 * time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, lint}}, now)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642\n"+
				"✗ Lint  [pull_request]  45s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433644\n", out.String())
		})

		t.Run("a run with an attempt above 1 shows its attempt number, and a run at attempt 1 shows none", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 2, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(7*time.Minute + 33*time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, deploy}}, now)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"✓ Deploy  [workflow_run]  7m 33s  attempt 2  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
			}, runLines(out.String()))
		})

		t.Run("a run in progress shows its run time so far", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, started.Add(95*time.Second))

			require.NoError(t, err)
			require.Equal(t, []string{"● Deploy  [workflow_run]  1m 35s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650"}, runLines(out.String()))
		})

		t.Run("a skipped run shows skipped in place of a run time", func(t *testing.T) {
			var out bytes.Buffer
			notify := pipeline.Run{WorkflowName: "Notify", Event: "workflow_run", Status: "completed", Conclusion: "skipped", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433677", StartedAt: started, EndedAt: started.Add(2 * time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{notify}}, now)

			require.NoError(t, err)
			require.Equal(t, []string{"– Notify  [workflow_run]  skipped  https://github.com/hpcsc/gh-pipeline/actions/runs/30433677"}, runLines(out.String()))
		})

		t.Run("a run that has not started shows its status in place of a run time", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "waiting", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now)

			require.NoError(t, err)
			require.Equal(t, []string{"○ Deploy  [workflow_run]  waiting  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650"}, runLines(out.String()))
		})

		t.Run("leaves out the control characters of the workflow name", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI\r\x1b[2K", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now)

			require.NoError(t, err)
			require.Equal(t, []string{"✓ CI[2K  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642"}, runLines(out.String()))
		})
	})

	t.Run("status icon", func(t *testing.T) {
		icons := []struct {
			status     string
			conclusion string
			icon       string
		}{
			{status: "completed", conclusion: "success", icon: "✓"},
			{status: "completed", conclusion: "skipped", icon: "–"},
			{status: "completed", conclusion: "neutral", icon: "–"},
			{status: "completed", conclusion: "failure", icon: "✗"},
			{status: "completed", conclusion: "timed_out", icon: "✗"},
			{status: "completed", conclusion: "startup_failure", icon: "✗"},
			{status: "completed", conclusion: "cancelled", icon: "⊘"},
			{status: "in_progress", icon: "●"},
			{status: "queued", icon: "○"},
			{status: "waiting", icon: "○"},
		}
		for _, icon := range icons {
			t.Run(icon.status+" "+icon.conclusion+" shows "+icon.icon, func(t *testing.T) {
				var out bytes.Buffer
				run := pipeline.Run{WorkflowName: "CI", Event: "push", Status: icon.status, Conclusion: icon.conclusion, Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(time.Minute)}

				err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}, now)

				require.NoError(t, err)
				require.Equal(t, icon.icon, strings.Fields(runLines(out.String())[0])[0])
			})
		}
	})

	t.Run("run time", func(t *testing.T) {
		runTimes := []struct {
			runTime time.Duration
			shows   string
		}{
			{runTime: 5*time.Second + 900*time.Millisecond, shows: "5s"},
			{runTime: 59 * time.Second, shows: "59s"},
			{runTime: time.Minute, shows: "1m 00s"},
			{runTime: 6*time.Minute + 5*time.Second, shows: "6m 05s"},
			{runTime: 59*time.Minute + 59*time.Second, shows: "59m 59s"},
			{runTime: time.Hour, shows: "1h 00m"},
			{runTime: time.Hour + 59*time.Minute, shows: "1h 59m"},
			{runTime: 2*time.Hour + 5*time.Minute + 30*time.Second, shows: "2h 05m"},
		}
		for _, runTime := range runTimes {
			t.Run(runTime.runTime.String()+" shows "+runTime.shows, func(t *testing.T) {
				var out bytes.Buffer
				ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(runTime.runTime)}

				err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now)

				require.NoError(t, err)
				require.Equal(t, []string{"✓ CI  [push]  " + runTime.shows + "  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642"}, runLines(out.String()))
			})
		}

		t.Run("a run in progress that started after the local clock shows 0s", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, started.Add(-3*time.Second))

			require.NoError(t, err)
			require.Equal(t, []string{"● Deploy  [workflow_run]  0s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650"}, runLines(out.String()))
		})
	})
}

func firstLine(out string) string {
	line, _, _ := strings.Cut(out, "\n")
	return line
}

func runLines(out string) []string {
	_, runs, _ := strings.Cut(out, "\n\n")
	return strings.Split(strings.TrimSuffix(runs, "\n"), "\n")
}

type closedPipe struct{}

func (closedPipe) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}
