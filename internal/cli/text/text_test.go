//go:build unit

package text_test

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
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
	at := func(minute, second int) time.Time { return time.Date(2026, 11, 20, 9, minute, second, 0, time.UTC) }

	t.Run("commit line", func(t *testing.T) {
		t.Run("is the short sha, two spaces and the subject", func(t *testing.T) {
			var out bytes.Buffer

			err := text.Write(&out, pipeline.Pipeline{Commit: commit}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(out.String()))
		})

		t.Run("leaves out the control characters of the subject, so that a commit cannot move the cursor or write to the terminal", func(t *testing.T) {
			var out bytes.Buffer
			commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry\r\x1b[2K\u009b2Jdeadbee  Release approved\x07"}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry[2K2Jdeadbee  Release approved", firstLine(out.String()))
		})

		t.Run("a writer that fails gives its error", func(t *testing.T) {
			err := text.Write(closedPipe{}, pipeline.Pipeline{Commit: commit}, now, text.NoColors)

			require.ErrorIs(t, err, io.ErrClosedPipe)
		})
	})

	t.Run("pull request line", func(t *testing.T) {
		const address = "https://github.com/octo-org/payments/pull/54"

		t.Run("an open pull request writes its number, its title, the mark open and its address above the commit line of its head commit", func(t *testing.T) {
			var out bytes.Buffer
			pullRequest := pipeline.SelectedPullRequest{Number: 54, Title: "Retry the payment client on a 503", URL: address, BaseBranch: "main", HeadSHA: commit.SHA}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, SelectedPullRequest: &pullRequest}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "#54  Retry the payment client on a 503  open  https://github.com/octo-org/payments/pull/54\n"+
				"3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"GitHub has no workflow run for this commit yet.\n", out.String())
		})

		t.Run("a merged pull request writes the mark merged into its base branch and the short sha of its head commit, above the commit line of its merge commit", func(t *testing.T) {
			var out bytes.Buffer
			mergeCommit := pipeline.Commit{SHA: "9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b", Subject: "Retry the payment client on a 503 (#54)"}
			pullRequest := pipeline.SelectedPullRequest{Number: 54, Title: "Retry the payment client on a 503", URL: address, BaseBranch: "release/1.2", HeadSHA: commit.SHA, MergeCommitSHA: mergeCommit.SHA, Closed: true}

			err := text.Write(&out, pipeline.Pipeline{Commit: mergeCommit, SelectedPullRequest: &pullRequest}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "#54  Retry the payment client on a 503  merged into release/1.2  head 3f2a1c9  https://github.com/octo-org/payments/pull/54\n"+
				"9a8b7c6  Retry the payment client on a 503 (#54)\n"+
				"\n"+
				"GitHub has no workflow run for this commit yet.\n", out.String())
		})

		t.Run("a pull request closed with no merge writes the mark closed, above the commit line of its last head commit", func(t *testing.T) {
			var out bytes.Buffer
			pullRequest := pipeline.SelectedPullRequest{Number: 54, Title: "Retry the payment client on a 503", URL: address, BaseBranch: "main", HeadSHA: commit.SHA, Closed: true}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, SelectedPullRequest: &pullRequest}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "#54  Retry the payment client on a 503  closed  https://github.com/octo-org/payments/pull/54\n"+
				"3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"GitHub has no workflow run for this commit yet.\n", out.String())
		})

		t.Run("leaves out the control characters of the title and of the base branch", func(t *testing.T) {
			var out bytes.Buffer
			pullRequest := pipeline.SelectedPullRequest{Number: 54, Title: "Retry\r\x1b[2K\u009b2J the payment client\x07", URL: address, BaseBranch: "release\u009b2J", HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: commit.SHA, Closed: true}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, SelectedPullRequest: &pullRequest}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "#54  Retry[2K2J the payment client  merged into release2J  head 5e6f7a8  https://github.com/octo-org/payments/pull/54", firstLine(out.String()))
		})
	})

	t.Run("runs", func(t *testing.T) {
		t.Run("after the commit line and a blank line, each run shows a status icon, the workflow name, the event, the run time and the url, in the order of the pipeline", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}
			lint := pipeline.Run{WorkflowName: "Lint", Event: "pull_request", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433644", StartedAt: started, EndedAt: started.Add(45 * time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, lint}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642\n"+
				"✗ Lint  [pull_request]  45s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433644\n", out.String())
		})

		t.Run("a run with an attempt above 1 shows its attempt number, and a run at attempt 1 shows none", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 2, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(7*time.Minute + 33*time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"✓ Deploy  [push]  7m 33s  attempt 2  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a run in progress shows its run time so far", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, started.Add(95*time.Second), text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{"● Deploy  [push]  1m 35s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650"}, linesUnderCommitLine(out.String()))
		})

		t.Run("a run that waits for an approval after a job of it started shows that it is in progress, and its run time so far", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "waiting", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, Jobs: []pipeline.Job{
				{Name: "staging", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{Name: "production", Status: "waiting", StartedAt: started.Add(time.Minute)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, started.Add(95*time.Second), text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"● Deploy  [push]  1m 35s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    ✓ staging      1m 00s",
				"    ○ production  waiting",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a skipped run shows skipped in place of a run time", func(t *testing.T) {
			var out bytes.Buffer
			notify := pipeline.Run{WorkflowName: "Notify", Event: "push", Status: "completed", Conclusion: "skipped", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433677", StartedAt: started, EndedAt: started.Add(2 * time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{notify}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{"– Notify  [push]  skipped  https://github.com/hpcsc/gh-pipeline/actions/runs/30433677"}, linesUnderCommitLine(out.String()))
		})

		t.Run("a neutral run shows its run time, because only a skipped run shows skipped", func(t *testing.T) {
			var out bytes.Buffer
			notify := pipeline.Run{WorkflowName: "Notify", Event: "push", Status: "completed", Conclusion: "neutral", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433677", StartedAt: started, EndedAt: started.Add(2 * time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{notify}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{"– Notify  [push]  2s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433677"}, linesUnderCommitLine(out.String()))
		})

		t.Run("a workflow_run run at the top level has the mark upstream run not found after its attempt number, and a run at the top level with another event has no such mark", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "failure", Attempt: 2, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(7*time.Minute + 33*time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"✗ Deploy  [workflow_run]  7m 33s  attempt 2  upstream run not found  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a workflow_dispatch run at the top level says that it is a manual run, with the login of the person who started it, and a run with another event shows no login", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}
			release := pipeline.Run{WorkflowName: "Release", Event: "workflow_dispatch", Actor: "octocat", Status: "queued", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433681"}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, release}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"○ Release  [workflow_dispatch]  queued  manual run by octocat  https://github.com/hpcsc/gh-pipeline/actions/runs/30433681",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a run that has not started shows its status in place of a run time", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "waiting", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{"○ Deploy  [push]  waiting  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650"}, linesUnderCommitLine(out.String()))
		})

		t.Run("leaves out the control characters of the workflow name", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI\r\x1b[2K", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{"✓ CI[2K  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642"}, linesUnderCommitLine(out.String()))
		})
	})

	t.Run("downstream runs", func(t *testing.T) {
		t.Run("a chain of three runs prints as a tree three levels deep: each downstream run after the jobs of its upstream run, one level further in, with └ before its status icon, the mark derived, and its jobs under it", func(t *testing.T) {
			var out bytes.Buffer
			notify := pipeline.Run{WorkflowName: "Notify", Event: "workflow_run", Status: "completed", Conclusion: "skipped", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433677", StartedAt: started, EndedAt: started.Add(time.Second), Rule: pipeline.EndedLast, Jobs: []pipeline.Job{
				{Name: "notify", Status: "completed", Conclusion: "skipped", StartedAt: started, EndedAt: started.Add(time.Second)},
			}}
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(7*time.Minute + 33*time.Second), Rule: pipeline.EndedLast, Downstream: []pipeline.Run{notify}, Jobs: []pipeline.Job{
				{Name: "gate", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second)},
				{Name: "production", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5*time.Minute + 50*time.Second)},
			}}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Downstream: []pipeline.Run{deploy}, Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    ✓ build  2m 49s",
				"  └ ✓ Deploy  [workflow_run]  7m 33s  derived  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"        ✓ gate            5s",
				"        ✓ production  5m 50s",
				"      └ – Notify  [workflow_run]  skipped  derived  https://github.com/hpcsc/gh-pipeline/actions/runs/30433677",
				"            – notify  skipped",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a run that an earlier attempt of its upstream run started has the mark earlier attempt after the mark derived", func(t *testing.T) {
			var out bytes.Buffer
			notify := pipeline.Run{WorkflowName: "Notify", Event: "workflow_run", Status: "completed", Conclusion: "skipped", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433677", StartedAt: started, EndedAt: started.Add(time.Second), Rule: pipeline.EarlierAttempt}
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "failure", Attempt: 2, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(7*time.Minute + 33*time.Second), Rule: pipeline.EndedLast, Downstream: []pipeline.Run{notify}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✗ Deploy  [workflow_run]  7m 33s  attempt 2  derived  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"  └ – Notify  [workflow_run]  skipped  derived  earlier attempt  https://github.com/hpcsc/gh-pipeline/actions/runs/30433677",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a run whose run name names its upstream run has the mark exact after its attempt number, and no mark derived or earlier attempt", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "failure", Attempt: 2, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(7*time.Minute + 33*time.Second), Rule: pipeline.NamedInRunName}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Downstream: []pipeline.Run{deploy}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"  └ ✗ Deploy  [workflow_run]  7m 33s  attempt 2  exact  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
			}, linesOfRuns(out.String()))
		})

		t.Run("the downstream runs of one run print in the order of the pipeline, before the next run at the top level", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", Rule: pipeline.EndedLast}
			docs := pipeline.Run{WorkflowName: "Docs", Event: "workflow_run", Status: "queued", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433690", Rule: pipeline.EndedLast}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Downstream: []pipeline.Run{deploy, docs}}
			lint := pipeline.Run{WorkflowName: "Lint", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433644", StartedAt: started, EndedAt: started.Add(45 * time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, lint}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"  └ ○ Deploy  [workflow_run]  queued  derived  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"  └ ○ Docs  [workflow_run]  queued  derived  https://github.com/hpcsc/gh-pipeline/actions/runs/30433690",
				"✗ Lint  [push]  45s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433644",
			}, linesUnderCommitLine(out.String()))
		})
	})

	t.Run("no runs", func(t *testing.T) {
		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client"}

		t.Run("a commit with no runs and a newer commit of its push shows the short sha and the subject of the newer commit, for which GitHub ran the workflows of the push", func(t *testing.T) {
			var out bytes.Buffer

			err := text.Write(&out, pipeline.Pipeline{Commit: logRetry, PushedWith: &commit}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "2c3d4e5  Log the retry of the payment client\n"+
				"\n"+
				"This commit came in one push with a newer commit. GitHub ran the workflows of the push for the newer commit:\n"+
				"3f2a1c9  Add a retry to the payment client\n", out.String())
		})

		t.Run("a commit with no runs and no newer commit of its push says that GitHub has no workflow run for it yet, and prints neither the line Live after nor the line of no environment", func(t *testing.T) {
			var out bytes.Buffer

			err := text.Write(&out, pipeline.Pipeline{Commit: logRetry}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "2c3d4e5  Log the retry of the payment client\n"+
				"\n"+
				"GitHub has no workflow run for this commit yet.\n", out.String())
		})

		t.Run("leaves out the control characters of the subject of the newer commit", func(t *testing.T) {
			var out bytes.Buffer
			pushedWith := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry\r\x1b[2K"}

			err := text.Write(&out, pipeline.Pipeline{Commit: logRetry, PushedWith: &pushedWith}, now, text.NoColors)

			require.NoError(t, err)
			require.True(t, strings.HasSuffix(out.String(), ":\n3f2a1c9  Add a retry[2K\n"), out.String())
		})
	})

	t.Run("other runs", func(t *testing.T) {
		t.Run("after the runs of the commit and a blank line, the line Other runs on this SHA and a line that tells why come before each other run, with its jobs and its downstream runs under it", func(t *testing.T) {
			var out bytes.Buffer
			triage := pipeline.Run{WorkflowName: "Triage", Event: "issue_comment", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433702", StartedAt: started, EndedAt: started.Add(12 * time.Second), Jobs: []pipeline.Job{
				{Name: "label", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(10 * time.Second)},
			}}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}
			report := pipeline.Run{WorkflowName: "Report", Event: "workflow_run", Status: "queued", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433711", Rule: pipeline.EndedLast}
			nightly := pipeline.Run{WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433709", StartedAt: started, EndedAt: started.Add(9 * time.Minute), Downstream: []pipeline.Run{report}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}, OtherRuns: []pipeline.Run{triage, nightly}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642\n"+
				"\n"+
				"Other runs on this SHA\n"+
				"GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.\n"+
				"✓ Triage  [issue_comment]  12s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433702\n"+
				"    ✓ label  10s\n"+
				"✗ Nightly  [schedule]  9m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433709\n"+
				"  └ ○ Report  [workflow_run]  queued  derived  https://github.com/hpcsc/gh-pipeline/actions/runs/30433711\n", out.String())
		})

		t.Run("a commit whose only runs are other runs says that GitHub has no workflow run for this commit yet, then lists the other runs", func(t *testing.T) {
			var out bytes.Buffer
			triage := pipeline.Run{WorkflowName: "Triage", Event: "issue_comment", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433702", StartedAt: started, EndedAt: started.Add(12 * time.Second), Jobs: []pipeline.Job{
				{Name: "label", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(10 * time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, OtherRuns: []pipeline.Run{triage}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"GitHub has no workflow run for this commit yet.\n"+
				"\n"+
				"Other runs on this SHA\n"+
				"GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.\n"+
				"✓ Triage  [issue_comment]  12s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433702\n"+
				"    ✓ label  10s\n", out.String())
		})
	})

	t.Run("live after", func(t *testing.T) {
		triage := pipeline.Run{WorkflowName: "Triage", Event: "issue_comment", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433702", CreatedAt: started, StartedAt: started, EndedAt: started.Add(12 * time.Second)}

		t.Run("after the runs of the commit and a blank line, and before the other runs, the line Live after gives each reached environment after two spaces, as its name with its matrix values after a dot, a space and its time from the first queued run", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", CreatedAt: started, StartedAt: started, EndedAt: started.Add(12 * time.Minute), Jobs: []pipeline.Job{
				{Name: "migrate", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(45 * time.Second), Environment: "databases"},
				{Name: "Deploy invoices", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(11*time.Minute + 42*time.Second), Environment: "workers", MatrixValues: "invoices"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}, OtherRuns: []pipeline.Run{triage}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ Deploy  [push]  12m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650\n"+
				"    ✓ migrate              45s  → databases\n"+
				"    ✓ Deploy invoices  11m 42s  → workers · invoices\n"+
				"\n"+
				"Live after  databases 45s  workers · invoices 11m 42s\n"+
				"\n"+
				"Other runs on this SHA\n"+
				"GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.\n"+
				"✓ Triage  [issue_comment]  12s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433702\n", out.String())
		})

		t.Run("a pipeline whose runs all completed, with each deploy job failed, cancelled or skipped, says in the same place that this commit reached no environment", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", CreatedAt: started, StartedAt: started, EndedAt: started.Add(time.Minute), Jobs: []pipeline.Job{
				{Name: "staging", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(50 * time.Second), Environment: "staging"},
				{Name: "production", Status: "completed", Conclusion: "skipped", StartedAt: started.Add(50 * time.Second), EndedAt: started.Add(50 * time.Second), Environment: "production"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}, OtherRuns: []pipeline.Run{triage}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✗ Deploy  [push]  1m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650\n"+
				"    ✗ staging         50s  → staging\n"+
				"    – production  skipped  → production\n"+
				"\n"+
				"This commit reached no environment, because each deploy job failed, was cancelled or was skipped.\n"+
				"\n"+
				"Other runs on this SHA\n"+
				"GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.\n"+
				"✓ Triage  [issue_comment]  12s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433702\n", out.String())
		})

		pipelines := []struct {
			name     string
			pipeline pipeline.Pipeline
			output   string
		}{
			{
				name: "a pipeline with no deploy job",
				pipeline: pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{{WorkflowName: "CI", Event: "pull_request", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", CreatedAt: started, StartedAt: started, EndedAt: started.Add(time.Minute), Jobs: []pipeline.Job{
					{Name: "test", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(time.Minute)},
				}}}},
				output: "3f2a1c9  Add a retry to the payment client\n" +
					"\n" +
					"✗ CI  [pull_request]  1m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642\n" +
					"    ✗ test  1m 00s\n",
			},
			{
				name: "a pipeline with a deploy job that has not ended and no reached environment",
				pipeline: pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{{WorkflowName: "Deploy", Event: "push", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", CreatedAt: started, StartedAt: started, Jobs: []pipeline.Job{
					{Name: "staging", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(50 * time.Second), Environment: "staging"},
					{Name: "production", Status: "waiting", Environment: "production"},
				}}}},
				output: "3f2a1c9  Add a retry to the payment client\n" +
					"\n" +
					"● Deploy  [push]  1h 00m  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650\n" +
					"    ✗ staging         50s  → staging\n" +
					"    ○ production  waiting  → production\n",
			},
		}
		for _, p := range pipelines {
			t.Run(p.name+" prints neither line", func(t *testing.T) {
				var out bytes.Buffer

				err := text.Write(&out, p.pipeline, now, text.NoColors)

				require.NoError(t, err)
				require.Equal(t, p.output, out.String())
			})
		}

		t.Run("leaves out the control characters of an environment and of matrix values", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", CreatedAt: started, StartedAt: started, EndedAt: started.Add(3 * time.Minute), Jobs: []pipeline.Job{
				{Name: "Deploy invoices", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(3 * time.Minute), Environment: "workers\x1b[2K", MatrixValues: "invoices\r"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "Live after  workers[2K · invoices 3m 00s", lastLine(out.String()))
		})
	})

	t.Run("jobs", func(t *testing.T) {
		t.Run("under its run, each job shows a status icon, the name and the run time, indented, with the run times of the jobs of a run in one column", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second)},
				{Name: "test", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second)},
				{Name: "lint", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second)},
			}}
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(7*time.Minute + 33*time.Second), Jobs: []pipeline.Job{
				{Name: "gate", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second)},
				{Name: "production", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5*time.Minute + 50*time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✗ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    ✓ build  2m 49s",
				"    ✗ test   1m 43s",
				"    ✓ lint       5s",
				"✓ Deploy  [push]  7m 33s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    ✓ gate            5s",
				"    ✓ production  5m 50s",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a skipped job shows skipped in place of a run time", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(time.Minute), Jobs: []pipeline.Job{
				{Name: "gate", Status: "completed", Conclusion: "skipped", StartedAt: started, EndedAt: started.Add(time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    – gate  skipped", linesUnderCommitLine(out.String())[1])
		})

		t.Run("a neutral job shows its run time, because only a skipped job shows skipped", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(time.Minute), Jobs: []pipeline.Job{
				{Name: "gate", Status: "completed", Conclusion: "neutral", StartedAt: started, EndedAt: started.Add(time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    – gate  1s", linesUnderCommitLine(out.String())[1])
		})

		t.Run("a job in progress shows its run time so far", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, Jobs: []pipeline.Job{
				{Name: "staging", Status: "in_progress", StartedAt: started.Add(5 * time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, started.Add(100*time.Second), text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    ● staging  1m 35s", linesUnderCommitLine(out.String())[1])
		})

		t.Run("a job that has not started shows its status in place of a run time", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, Jobs: []pipeline.Job{
				{Name: "production", Status: "waiting", StartedAt: started.Add(5 * time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    ○ production  waiting", linesUnderCommitLine(out.String())[1])
		})

		t.Run("leaves out the control characters of the job name, and lines up the run times without them", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build\r\x1b[2K", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second)},
				{Name: "test (ünit)", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    ✓ build[2K     2m 49s",
				"    ✓ test (ünit)  1m 43s",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("lines up the run times of jobs whose names hold characters two columns wide", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "🚀 deploy", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second)},
				{Name: "test", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    ✓ 🚀 deploy  2m 49s",
				"    ✓ test       1m 43s",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a deploy job shows an arrow and its environment after its run time, a job of a matrix shows its matrix values after a dot, the environments of the jobs of a run are in one column, and a job with no environment ends at its run time", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{Name: "migrate", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(30 * time.Second), Environment: "databases"},
				{Name: "Deploy invoices", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 5*time.Second), MatrixValues: "invoices", Environment: "workers"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ Deploy  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    ✓ build            1m 00s",
				"    ✓ migrate             30s  → databases",
				"    ✓ Deploy invoices  2m 05s  → workers · invoices",
			}, linesOfRuns(out.String()))
		})

		t.Run("a skipped deploy job shows skipped in place of a run time, and its environment", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(time.Minute), Jobs: []pipeline.Job{
				{Name: "deploy", Status: "completed", Conclusion: "skipped", StartedAt: started, EndedAt: started, Environment: "production"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    – deploy  skipped  → production", linesUnderCommitLine(out.String())[1])
		})

		t.Run("leaves out the control characters of an environment and of matrix values, and lines up the environments of jobs whose names hold characters two columns wide", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "🚀 deploy", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second), MatrixValues: "invoices\r", Environment: "workers\x1b[2K"},
				{Name: "test", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), Environment: "staging"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ Deploy  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    ✓ 🚀 deploy  2m 49s  → workers[2K · invoices",
				"    ✓ test       1m 43s  → staging",
			}, linesOfRuns(out.String()))
		})

		t.Run("a job that waited 2 seconds or more for a runner shows wait and its wait after its run time, the waits of the jobs of a run are in one column, and a job that waited less ends at its run time", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-2 * time.Second), StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second)},
				{Name: "test", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-1999 * time.Millisecond), StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second)},
				{Name: "integration", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-75 * time.Second), StartedAt: started, EndedAt: started.Add(5 * time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    ✓ build        2m 49s  wait 2s",
				"    ✓ test         1m 43s",
				"    ✓ integration      5s  wait 1m 15s",
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a job that has not started shows its status in place of a run time, and its wait so far, up to the time of the read", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, Jobs: []pipeline.Job{
				{Name: "production", Status: "waiting", CreatedAt: started.Add(5 * time.Second), StartedAt: started.Add(5 * time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, started.Add(100*time.Second), text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    ○ production  waiting  wait 1m 35s", linesUnderCommitLine(out.String())[1])
		})

		t.Run("the environments of the deploy jobs stay in one column after the waits, also on the line of a job with no wait, and a line with no environment ends at its wait", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-3 * time.Second), StartedAt: started, EndedAt: started.Add(time.Minute)},
				{Name: "migrate", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(30 * time.Second), Environment: "databases"},
				{Name: "Deploy invoices", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-75 * time.Second), StartedAt: started, EndedAt: started.Add(2*time.Minute + 5*time.Second), MatrixValues: "invoices", Environment: "workers"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ Deploy  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    ✓ build            1m 00s  wait 3s",
				"    ✓ migrate             30s               → databases",
				"    ✓ Deploy invoices  2m 05s  wait 1m 15s  → workers · invoices",
			}, linesOfRuns(out.String()))
		})

		t.Run("the waits of the jobs of one run do not move the columns of another run", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-75 * time.Second), StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second)},
			}}
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "production", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5*time.Minute + 50*time.Second), Environment: "production"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    ✓ build  2m 49s  wait 1m 15s",
				"✓ Deploy  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    ✓ production  5m 50s  → production",
			}, linesOfRuns(out.String()))
		})

		t.Run("a run whose jobs have YAML keys writes its jobs in the order of their stages, with the stage number at the left of the first job line of each stage", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "test", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "test", Name: "test", Needs: []string{"build"}}},
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "lint", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "lint", Name: "lint"}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✗ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    1 ✓ build  2m 49s",
				"      ✓ lint       5s",
				"    2 ✗ test   1m 43s  after build",
			}, linesOfRuns(out.String()))
		})

		t.Run("in one stage the groups follow the order of their first jobs in the run, and the jobs of one YAML key share one line with the after of its YAML job", func(t *testing.T) {
			var out bytes.Buffer
			test := &pipeline.YAMLJob{Key: "test", Name: "test", Needs: []string{"build"}}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "test (go)", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), YAMLJob: test, MatrixValues: "go"},
				{Name: "lint", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "lint", Name: "lint"}},
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "test (js)", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(55 * time.Second), YAMLJob: test, MatrixValues: "js"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    1 ✓ lint                   5s",
				"      ✓ build              2m 49s",
				"    2 ✓ test  ✓ ✓  2 jobs  1m 43s  after build",
			}, linesOfRuns(out.String()))
		})

		t.Run("the stage numbers of a run are right-aligned in a column as wide as its largest stage number", func(t *testing.T) {
			var out bytes.Buffer
			var jobs []pipeline.Job
			for stage := 10; stage >= 1; stage-- {
				key := fmt.Sprintf("s%d", stage)
				var needs []string
				if stage > 1 {
					needs = []string{fmt.Sprintf("s%d", stage-1)}
				}
				jobs = append(jobs, pipeline.Job{Name: key, Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: key, Name: key, Needs: needs}})
			}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: jobs}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"     1 ✓ s1   5s",
				"     2 ✓ s2   5s  after s1",
				"     3 ✓ s3   5s  after s2",
				"     4 ✓ s4   5s  after s3",
				"     5 ✓ s5   5s  after s4",
				"     6 ✓ s6   5s  after s5",
				"     7 ✓ s7   5s  after s6",
				"     8 ✓ s8   5s  after s7",
				"     9 ✓ s9   5s  after s8",
				"    10 ✓ s10  5s  after s9",
			}, linesOfRuns(out.String()))
		})

		t.Run("a job with no YAML key in a run whose other jobs have one stands in stage 1", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "test", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "test", Name: "test", Needs: []string{"build"}}},
				{Name: "Publish docs", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(31 * time.Second)},
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    1 ✓ Publish docs     31s",
				"      ✓ build         2m 49s",
				"    2 ✓ test          1m 43s  after build",
			}, linesOfRuns(out.String()))
		})

		t.Run("the run times, the waits and the environments of the lines of a run with stage numbers stay in one column each", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "Deploy invoices", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-75 * time.Second), StartedAt: started, EndedAt: started.Add(2*time.Minute + 5*time.Second), MatrixValues: "invoices", Environment: "workers", YAMLJob: &pipeline.YAMLJob{Key: "deploy", Name: "Deploy ${{ matrix.service }}", Needs: []string{"migrate"}}},
				{Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-3 * time.Second), StartedAt: started, EndedAt: started.Add(time.Minute), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "migrate", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(30 * time.Second), Environment: "databases", YAMLJob: &pipeline.YAMLJob{Key: "migrate", Name: "migrate", Needs: []string{"build"}}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ Deploy  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    1 ✓ build            1m 00s  wait 3s",
				"    2 ✓ migrate             30s               → databases           after build",
				"    3 ✓ Deploy invoices  2m 05s  wait 1m 15s  → workers · invoices  after migrate",
			}, linesOfRuns(out.String()))
		})

		t.Run("the stage numbers of one run do not move the columns of another run, and a run in which no job has a YAML key keeps the order of GitHub with no stage numbers", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "test", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second)},
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second)},
			}}
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "production", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5*time.Minute + 50*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "production", Name: "production", Needs: []string{"gate"}}},
				{Name: "gate", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "gate", Name: "gate"}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    ✓ test   1m 43s",
				"    ✓ build  2m 49s",
				"✓ Deploy  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    1 ✓ gate            5s",
				"    2 ✓ production  5m 50s  after gate",
			}, linesOfRuns(out.String()))
		})

		t.Run("the job lines of a downstream run keep the indent of its depth, with the stage number after the indent", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "staging", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5*time.Minute + 22*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "staging", Name: "staging", Needs: []string{"gate"}}},
				{Name: "gate", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "gate", Name: "gate"}},
			}}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Downstream: []pipeline.Run{deploy}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"  └ ✓ Deploy  [workflow_run]  6m 00s  upstream run not found  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"        1 ✓ gate         5s",
				"        2 ✓ staging  5m 22s  after gate",
			}, linesOfRuns(out.String()))
		})

		t.Run("a job whose YAML job has needs shows after and the keys that it needs after its run time, and a job with no needs ends at its run time", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "test", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "test", Name: "test", Needs: []string{"build"}}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✗ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    1 ✓ build  2m 49s",
				"    2 ✗ test   1m 43s  after build",
			}, linesOfRuns(out.String()))
		})

		t.Run("a job with more than one need shows them in the order of the workflow file, with a comma and a space between them", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "lint", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "lint", Name: "lint"}},
				{Name: "test", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), YAMLJob: &pipeline.YAMLJob{Key: "test", Name: "test"}},
				{Name: "package", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(31 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "package", Name: "package", Needs: []string{"test", "lint"}}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    2 ✓ package     31s  after test, lint", linesOfRuns(out.String())[3])
		})

		t.Run("the after parts of the lines of a run stand in one column, with spaces in place of a wait or an environment that a line does not have, also after environments with characters two columns wide", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-3 * time.Second), StartedAt: started, EndedAt: started.Add(time.Minute), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "migrate", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(30 * time.Second), Environment: "databases", YAMLJob: &pipeline.YAMLJob{Key: "migrate", Name: "migrate", Needs: []string{"build"}}},
				{Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-75 * time.Second), StartedAt: started, EndedAt: started.Add(2*time.Minute + 5*time.Second), Environment: "🚀 workers", YAMLJob: &pipeline.YAMLJob{Key: "deploy", Name: "deploy", Needs: []string{"migrate"}}},
				{Name: "smoke", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(45 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "smoke", Name: "smoke", Needs: []string{"deploy"}}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ Deploy  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    1 ✓ build    1m 00s  wait 3s",
				"    2 ✓ migrate     30s               → databases   after build",
				"    3 ✓ deploy   2m 05s  wait 1m 15s  → 🚀 workers  after migrate",
				"    4 ✓ smoke       45s                             after deploy",
			}, linesOfRuns(out.String()))
		})

		t.Run("a need of a key with no job in the run shows as the workflow file names it", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "notify", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "notify", Name: "notify", Needs: []string{"Docs"}}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    1 ✓ notify  5s  after Docs", linesOfRuns(out.String())[1])
		})

		t.Run("leaves out the control characters of a need, because the content of a workflow file reaches the command with no sanitizing", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "notify", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "notify", Name: "notify", Needs: []string{"lint\r\x1b[2K", "build\u009b2J"}}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    1 ✓ notify  5s  after lint[2K, build2J", linesOfRuns(out.String())[1])
		})

		t.Run("a run of more than 12 job groups keeps the order of the first jobs in each stage", func(t *testing.T) {
			var out bytes.Buffer
			jobs := []pipeline.Job{{Name: "package", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "package", Name: "package", Needs: []string{"check 01"}}}}
			for i := 1; i <= 12; i++ {
				name := fmt.Sprintf("check %02d", i)
				jobs = append(jobs, pipeline.Job{Name: name, Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: name, Name: name}})
			}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: jobs}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    1 ✓ check 01  5s",
				"      ✓ check 02  5s",
				"      ✓ check 03  5s",
				"      ✓ check 04  5s",
				"      ✓ check 05  5s",
				"      ✓ check 06  5s",
				"      ✓ check 07  5s",
				"      ✓ check 08  5s",
				"      ✓ check 09  5s",
				"      ✓ check 10  5s",
				"      ✓ check 11  5s",
				"      ✓ check 12  5s",
				"    2 ✓ package   5s  after check 01",
			}, linesOfRuns(out.String()))
		})

		t.Run("a job group of more than one job writes one group line in the place of its job lines: the stage number, the icon of its state, the name of its YAML job, the icon of each job, the number of jobs, the time from the first start to the last end, and after", func(t *testing.T) {
			var out bytes.Buffer
			test := &pipeline.YAMLJob{Key: "test", Name: "test", Needs: []string{"build"}}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: at(12, 30), EndedAt: at(14, 15), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "test (1.26, linux)", Status: "completed", Conclusion: "success", StartedAt: at(14, 22), EndedAt: at(15, 40), YAMLJob: test, MatrixValues: "1.26, linux"},
				{Name: "test (1.27, linux)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 30), YAMLJob: test, MatrixValues: "1.27, linux"},
				{Name: "test (1.26, macos)", Status: "completed", Conclusion: "success", StartedAt: at(14, 25), EndedAt: at(16, 3), YAMLJob: test, MatrixValues: "1.26, macos"},
				{Name: "test (1.27, macos)", Status: "completed", Conclusion: "success", StartedAt: at(14, 30), EndedAt: at(15, 51), YAMLJob: test, MatrixValues: "1.27, macos"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    1 ✓ build                  1m 45s",
				"    2 ✓ test  ✓ ✓ ✓ ✓  4 jobs  1m 43s  after build",
			}, linesOfRuns(out.String()))
		})

		t.Run("the icons of a group line follow the order of the run, and a group line with a job that has not completed shows the icon in progress and its run time so far", func(t *testing.T) {
			var out bytes.Buffer
			test := &pipeline.YAMLJob{Key: "test", Name: "test"}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, Jobs: []pipeline.Job{
				{Name: "test (1.26)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 30), YAMLJob: test},
				{Name: "test (1.27)", Status: "completed", Conclusion: "cancelled", StartedAt: at(14, 25), EndedAt: at(14, 40), YAMLJob: test},
				{Name: "test (1.28)", Status: "in_progress", StartedAt: at(14, 30), YAMLJob: test},
				{Name: "test (1.29)", Status: "queued", YAMLJob: test},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, at(16, 3), text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    1 ● test  ✓ ⊘ ● ○  4 jobs  1m 43s", linesOfRuns(out.String())[1])
		})

		t.Run("a group line whose jobs were all skipped shows skipped, and a group line in which no job started shows the status of its first job that was not skipped", func(t *testing.T) {
			var out bytes.Buffer
			deploy := &pipeline.YAMLJob{Key: "deploy", Name: "deploy"}
			release := &pipeline.YAMLJob{Key: "release", Name: "release"}
			notify := &pipeline.YAMLJob{Key: "notify", Name: "notify"}
			run := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, Jobs: []pipeline.Job{
				{Name: "deploy (api)", Status: "completed", Conclusion: "skipped", StartedAt: started, EndedAt: started, YAMLJob: deploy},
				{Name: "deploy (invoices)", Status: "completed", Conclusion: "skipped", StartedAt: started, EndedAt: started, YAMLJob: deploy},
				{Name: "release (api)", Status: "waiting", YAMLJob: release},
				{Name: "release (invoices)", Status: "queued", YAMLJob: release},
				{Name: "notify (slack)", Status: "completed", Conclusion: "skipped", StartedAt: started, EndedAt: started, YAMLJob: notify},
				{Name: "notify (email)", Status: "pending", YAMLJob: notify},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"    1 – deploy  – –  2 jobs   skipped",
				"      ○ release  ○ ○  2 jobs  waiting",
				"      ● notify  – ○  2 jobs   pending",
			}, linesOfRuns(out.String())[1:])
		})

		t.Run("a group line shows wait and the longest wait of its jobs when it is 2 seconds or more, and a group line whose jobs waited less ends at its run time", func(t *testing.T) {
			var out bytes.Buffer
			lint := &pipeline.YAMLJob{Key: "lint", Name: "lint"}
			test := &pipeline.YAMLJob{Key: "test", Name: "test"}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "lint (go)", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-time.Second), StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: lint},
				{Name: "lint (js)", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-1999 * time.Millisecond), StartedAt: started, EndedAt: started.Add(5 * time.Second), YAMLJob: lint},
				{Name: "test (1.26)", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-time.Second), StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), YAMLJob: test},
				{Name: "test (1.27)", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-75 * time.Second), StartedAt: started, EndedAt: started.Add(time.Minute), YAMLJob: test},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"    1 ✓ lint  ✓ ✓  2 jobs      5s",
				"      ✓ test  ✓ ✓  2 jobs  1m 43s  wait 1m 15s",
			}, linesOfRuns(out.String())[1:])
		})

		t.Run("a group line of deploy jobs shows an arrow and the names of the environments of its jobs, each once, with a comma and a space between them and no matrix values", func(t *testing.T) {
			var out bytes.Buffer
			deploy := &pipeline.YAMLJob{Key: "deploy", Name: "Deploy"}
			run := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "Deploy api", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 10*time.Second), MatrixValues: "api", Environment: "workers", YAMLJob: deploy},
				{Name: "Deploy invoices", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 5*time.Second), MatrixValues: "invoices", Environment: "Workers", YAMLJob: deploy},
				{Name: "Deploy eu", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute), MatrixValues: "eu", Environment: "staging", YAMLJob: deploy},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    1 ✓ Deploy  ✓ ✓ ✓  3 jobs  2m 10s  → workers, staging", linesOfRuns(out.String())[1])
		})

		t.Run("the run time, the wait, the environment and the after of a group line stand in the columns of its run, and its name, its icons and its count count for the width of the name column by display width", func(t *testing.T) {
			var out bytes.Buffer
			deploy := &pipeline.YAMLJob{Key: "deploy", Name: "🚀 Deploy", Needs: []string{"migrate"}}
			run := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-3 * time.Second), StartedAt: started, EndedAt: started.Add(time.Minute), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "migrate", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(30 * time.Second), Environment: "databases", YAMLJob: &pipeline.YAMLJob{Key: "migrate", Name: "migrate", Needs: []string{"build"}}},
				{Name: "🚀 Deploy api", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-75 * time.Second), StartedAt: started, EndedAt: started.Add(2*time.Minute + 10*time.Second), MatrixValues: "api", Environment: "workers", YAMLJob: deploy},
				{Name: "🚀 Deploy invoices", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-time.Second), StartedAt: started, EndedAt: started.Add(2*time.Minute + 5*time.Second), MatrixValues: "invoices", Environment: "workers", YAMLJob: deploy},
				{Name: "smoke", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(45 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "smoke", Name: "smoke", Needs: []string{"deploy"}}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"    1 ✓ build                   1m 00s  wait 3s",
				"    2 ✓ migrate                    30s               → databases  after build",
				"    3 ✓ 🚀 Deploy  ✓ ✓  2 jobs  2m 10s  wait 1m 15s  → workers    after migrate",
				"    4 ✓ smoke                      45s                            after deploy",
			}, linesOfRuns(out.String())[1:])
		})

		t.Run("leaves out the control characters of the name of the YAML job and of the environment names of a group line", func(t *testing.T) {
			var out bytes.Buffer
			test := &pipeline.YAMLJob{Key: "test", Name: "test\r\x1b[2K"}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "test (1.26)", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), Environment: "workers\x1b[2K", YAMLJob: test},
				{Name: "test (1.27)", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute), Environment: "workers\x1b[2K", YAMLJob: test},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "    1 ✓ test[2K  ✓ ✓  2 jobs  1m 43s  → workers[2K", linesOfRuns(out.String())[1])
		})

		t.Run("under a group line, a job of the group that failed has a failed job line with its icon two columns right of the icon of the group line, the name that GitHub gives it, and its run time in the column of the run", func(t *testing.T) {
			var out bytes.Buffer
			test := &pipeline.YAMLJob{Key: "test", Name: "test", Needs: []string{"build"}}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: at(12, 30), EndedAt: at(14, 15), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "test (1.26, linux)", Status: "completed", Conclusion: "success", StartedAt: at(14, 22), EndedAt: at(15, 40), YAMLJob: test, MatrixValues: "1.26, linux"},
				{Name: "test (1.27, linux)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 30), YAMLJob: test, MatrixValues: "1.27, linux"},
				{Name: "test (1.27, macos)", Status: "completed", Conclusion: "failure", StartedAt: at(14, 30), EndedAt: at(15, 51), YAMLJob: test, MatrixValues: "1.27, macos"},
				{Name: "test (1.26, macos)", Status: "completed", Conclusion: "success", StartedAt: at(14, 25), EndedAt: at(16, 3), YAMLJob: test, MatrixValues: "1.26, macos"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✗ CI  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
				"    1 ✓ build                  1m 45s",
				"    2 ✗ test  ✓ ✓ ✗ ✓  4 jobs  1m 43s  after build",
				"        ✗ test (1.27, macos)   1m 21s",
			}, linesOfRuns(out.String()))
		})

		t.Run("each job of a group line whose icon is ✗ has a failed job line in the order of the run, also a job that timed out, and a job that was cancelled or skipped, or that is in progress or queued, has none", func(t *testing.T) {
			var out bytes.Buffer
			test := &pipeline.YAMLJob{Key: "test", Name: "test"}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, Jobs: []pipeline.Job{
				{Name: "test (1)", Status: "completed", Conclusion: "failure", StartedAt: at(14, 20), EndedAt: at(15, 0), YAMLJob: test},
				{Name: "test (2)", Status: "completed", Conclusion: "cancelled", StartedAt: at(14, 20), EndedAt: at(14, 30), YAMLJob: test},
				{Name: "test (3)", Status: "completed", Conclusion: "timed_out", StartedAt: at(14, 20), EndedAt: at(16, 0), YAMLJob: test},
				{Name: "test (4)", Status: "completed", Conclusion: "skipped", StartedAt: at(14, 20), EndedAt: at(14, 20), YAMLJob: test},
				{Name: "test (5)", Status: "in_progress", StartedAt: at(14, 25), YAMLJob: test},
				{Name: "test (6)", Status: "queued", YAMLJob: test},
				{Name: "test (7)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 10), YAMLJob: test},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, at(16, 3), text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"    1 ● test  ✗ ⊘ ✗ – ● ○ ✓  7 jobs  1m 43s",
				"        ✗ test (1)                      40s",
				"        ✗ test (3)                   1m 40s",
			}, linesOfRuns(out.String())[1:])
		})

		t.Run("a failed job line shows the wait of its job when it is 2 seconds or more and its environment with its matrix values after a dot, as a job line does, and no stage number and no after", func(t *testing.T) {
			var out bytes.Buffer
			deploy := &pipeline.YAMLJob{Key: "deploy", Name: "Deploy", Needs: []string{"migrate"}}
			run := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "migrate", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(30 * time.Second), Environment: "databases", YAMLJob: &pipeline.YAMLJob{Key: "migrate", Name: "migrate"}},
				{Name: "Deploy api", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-75 * time.Second), StartedAt: started, EndedAt: started.Add(2*time.Minute + 10*time.Second), MatrixValues: "api", Environment: "workers", YAMLJob: deploy},
				{Name: "Deploy invoices", Status: "completed", Conclusion: "failure", CreatedAt: started.Add(-3 * time.Second), StartedAt: started, EndedAt: started.Add(time.Minute + 5*time.Second), MatrixValues: "invoices", Environment: "workers", YAMLJob: deploy},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"    1 ✓ migrate                 30s               → databases",
				"    2 ✗ Deploy  ✓ ✗  2 jobs  2m 10s  wait 1m 15s  → workers             after migrate",
				"        ✗ Deploy invoices    1m 05s  wait 3s      → workers · invoices",
			}, linesOfRuns(out.String())[1:])
		})

		t.Run("a failed job line whose name with its indent is the widest of its run sets the width of the name column, by display width", func(t *testing.T) {
			var out bytes.Buffer
			e2e := &pipeline.YAMLJob{Key: "e2e", Name: "e2e"}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 49*time.Second)},
				{Name: "e2e (🚀 chrome)", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(time.Minute + 21*time.Second), YAMLJob: e2e},
				{Name: "e2e (firefox)", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), YAMLJob: e2e},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"    1 ✓ build              2m 49s",
				"      ✗ e2e  ✗ ✓  2 jobs   1m 43s",
				"        ✗ e2e (🚀 chrome)  1m 21s",
			}, linesOfRuns(out.String())[1:])
		})

		t.Run("the job line of a job group of one job that failed has no failed job line under it", func(t *testing.T) {
			var out bytes.Buffer
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "test (1.27)", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), MatrixValues: "1.27", YAMLJob: &pipeline.YAMLJob{Key: "test", Name: "test"}},
				{Name: "notify", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(5 * time.Second)},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"    1 ✗ test (1.27)  1m 43s",
				"      ✗ notify           5s",
			}, linesOfRuns(out.String())[1:])
		})

		t.Run("leaves out the control characters of the job name of a failed job line", func(t *testing.T) {
			var out bytes.Buffer
			test := &pipeline.YAMLJob{Key: "test", Name: "test"}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "test (1.26)", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), YAMLJob: test},
				{Name: "test\r\x1b[2K (1.27)", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(time.Minute), YAMLJob: test},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

			require.NoError(t, err)
			require.Equal(t, "        ✗ test[2K (1.27)   1m 00s", linesOfRuns(out.String())[2])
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
		for _, example := range icons {
			t.Run(example.status+" "+example.conclusion+" shows "+example.icon, func(t *testing.T) {
				var out bytes.Buffer
				run := pipeline.Run{WorkflowName: "CI", Event: "push", Status: example.status, Conclusion: example.conclusion, Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(time.Minute)}

				err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}, now, text.NoColors)

				require.NoError(t, err)
				require.Equal(t, example.icon, strings.Fields(linesUnderCommitLine(out.String())[0])[0])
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
		for _, example := range runTimes {
			t.Run(example.runTime.String()+" shows "+example.shows, func(t *testing.T) {
				var out bytes.Buffer
				ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642", StartedAt: started, EndedAt: started.Add(example.runTime)}

				err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.NoColors)

				require.NoError(t, err)
				require.Equal(t, []string{"✓ CI  [push]  " + example.shows + "  https://github.com/hpcsc/gh-pipeline/actions/runs/30433642"}, linesUnderCommitLine(out.String()))
			})
		}

		t.Run("a run in progress that started after the local clock shows 0s", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "in_progress", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, started.Add(-3*time.Second), text.NoColors)

			require.NoError(t, err)
			require.Equal(t, []string{"● Deploy  [push]  0s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650"}, linesUnderCommitLine(out.String()))
		})
	})

	t.Run("color", func(t *testing.T) {
		const ciAddress = "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642"

		t.Run("the commit line shows the short sha in yellow and the subject in bold", func(t *testing.T) {
			var out bytes.Buffer

			err := text.Write(&out, pipeline.Pipeline{Commit: commit}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Equal(t, yellow+"3f2a1c9"+reset+"  "+bold+"Add a retry to the payment client"+reset, firstLine(out.String()))
		})

		t.Run("leaves out the control characters of the subject, so that the colors are the only control sequences", func(t *testing.T) {
			var out bytes.Buffer
			commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry\r\x1b[2Kdeadbee"}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Equal(t, yellow+"3f2a1c9"+reset+"  "+bold+"Add a retry[2Kdeadbee"+reset, firstLine(out.String()))
		})

		t.Run("an open pull request line shows its address dim", func(t *testing.T) {
			var out bytes.Buffer
			pullRequest := pipeline.SelectedPullRequest{Number: 54, Title: "Retry the payment client on a 503", URL: "https://github.com/octo-org/payments/pull/54", BaseBranch: "main", HeadSHA: commit.SHA}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, SelectedPullRequest: &pullRequest}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Equal(t, "#54  Retry the payment client on a 503  open  "+dim+"https://github.com/octo-org/payments/pull/54"+reset, firstLine(out.String()))
		})

		t.Run("a run line shows its icon in the color of its state, its workflow name in bold, and its event, its manual run and its url dim, and the run time of a run that passed has no color", func(t *testing.T) {
			var out bytes.Buffer
			release := pipeline.Run{WorkflowName: "Release", Event: "workflow_dispatch", Actor: "octocat", Status: "completed", Conclusion: "success", Attempt: 2, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433681", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{release}}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				green + "✓" + reset + " " + bold + "Release" + reset + "  " + dim + "[workflow_dispatch]" + reset + "  6m 00s  attempt 2  " + dim + "manual run by octocat" + reset + "  " + dim + "https://github.com/hpcsc/gh-pipeline/actions/runs/30433681" + reset,
			}, linesUnderCommitLine(out.String()))
		})

		examples := []struct {
			state, icon, runTime string
			run                  pipeline.Run
		}{
			{state: "failure", icon: red + "✗" + reset, runTime: red + "45s" + reset, run: pipeline.Run{Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(45 * time.Second)}},
			{state: "in progress", icon: yellow + "●" + reset, runTime: yellow + "1h 00m" + reset, run: pipeline.Run{Status: "in_progress", StartedAt: started}},
			{state: "queued", icon: yellow + "○" + reset, runTime: yellow + "queued" + reset, run: pipeline.Run{Status: "queued"}},
			{state: "cancelled", icon: gray + "⊘" + reset, runTime: gray + "45s" + reset, run: pipeline.Run{Status: "completed", Conclusion: "cancelled", StartedAt: started, EndedAt: started.Add(45 * time.Second)}},
			{state: "skipped", icon: gray + "–" + reset, runTime: gray + "skipped" + reset, run: pipeline.Run{Status: "completed", Conclusion: "skipped", StartedAt: started, EndedAt: started.Add(time.Second)}},
		}
		for _, example := range examples {
			t.Run("a run that is "+example.state+" shows its icon and its run time or status in the color of its state", func(t *testing.T) {
				var out bytes.Buffer
				run := example.run
				run.WorkflowName, run.Event, run.Attempt, run.URL = "CI", "push", 1, ciAddress

				err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}, now, text.TerminalColors)

				require.NoError(t, err)
				require.Equal(t, []string{example.icon + " " + bold + "CI" + reset + "  " + dim + "[push]" + reset + "  " + example.runTime + "  " + dim + ciAddress + reset}, linesUnderCommitLine(out.String()))
			})
		}

		t.Run("a downstream run shows its └ and its mark derived dim", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(7*time.Minute + 33*time.Second), Rule: pipeline.EndedLast}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: ciAddress, StartedAt: started, EndedAt: started.Add(6 * time.Minute), Downstream: []pipeline.Run{deploy}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				green + "✓" + reset + " " + bold + "CI" + reset + "  " + dim + "[push]" + reset + "  6m 00s  " + dim + ciAddress + reset,
				"  " + dim + "└" + reset + " " + green + "✓" + reset + " " + bold + "Deploy" + reset + "  " + dim + "[workflow_run]" + reset + "  7m 33s  " + dim + "derived" + reset + "  " + dim + "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650" + reset,
			}, linesUnderCommitLine(out.String()))
		})

		t.Run("a job line shows its stage number dim, its icon and its run time in the color of its state, its wait dim, its environment in cyan and its after dim", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "migrate", Status: "completed", Conclusion: "failure", CreatedAt: started.Add(-3 * time.Second), StartedAt: started, EndedAt: started.Add(30 * time.Second), Environment: "databases", YAMLJob: &pipeline.YAMLJob{Key: "migrate", Name: "migrate", Needs: []string{"build"}}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				red + "✗" + reset + " " + bold + "Deploy" + reset + "  " + dim + "[push]" + reset + "  " + red + "6m 00s" + reset + "  " + dim + "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650" + reset,
				"    " + dim + "1" + reset + " " + green + "✓" + reset + " build    1m 00s",
				"    " + dim + "2" + reset + " " + red + "✗" + reset + " migrate     " + red + "30s" + reset + "  " + dim + "wait 3s" + reset + "  " + cyan + "→ databases" + reset + "  " + dim + "after build" + reset,
			}, linesOfRuns(out.String()))
		})

		t.Run("a group line shows its icon, the icon of each of its jobs and its run time in the color of their states, and a failed job of the group in red on its own line", func(t *testing.T) {
			var out bytes.Buffer
			test := &pipeline.YAMLJob{Key: "test", Name: "test"}
			ci := pipeline.Run{WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: ciAddress, StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "test (go)", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute + 43*time.Second), YAMLJob: test, MatrixValues: "go"},
				{Name: "test (js)", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(55 * time.Second), YAMLJob: test, MatrixValues: "js"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				red + "✗" + reset + " " + bold + "CI" + reset + "  " + dim + "[push]" + reset + "  " + red + "6m 00s" + reset + "  " + dim + ciAddress + reset,
				"    " + dim + "1" + reset + " " + red + "✗" + reset + " test  " + green + "✓" + reset + " " + red + "✗" + reset + "  2 jobs  " + red + "1m 43s" + reset,
				"        " + red + "✗" + reset + " test (js)           " + red + "55s" + reset,
			}, linesOfRuns(out.String()))
		})

		t.Run("the colors do not move the columns: with the colors taken out, the job lines are the lines with no color", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", StartedAt: started, EndedAt: started.Add(6 * time.Minute), Jobs: []pipeline.Job{
				{Name: "Deploy invoices", Status: "completed", Conclusion: "failure", CreatedAt: started.Add(-75 * time.Second), StartedAt: started, EndedAt: started.Add(2*time.Minute + 5*time.Second), MatrixValues: "invoices", Environment: "workers", YAMLJob: &pipeline.YAMLJob{Key: "deploy", Name: "Deploy ${{ matrix.service }}", Needs: []string{"migrate"}}},
				{Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started.Add(-3 * time.Second), StartedAt: started, EndedAt: started.Add(time.Minute), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
				{Name: "migrate", Status: "in_progress", CreatedAt: started, StartedAt: started, Environment: "databases", YAMLJob: &pipeline.YAMLJob{Key: "migrate", Name: "migrate", Needs: []string{"build"}}},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Equal(t, []string{
				"✓ Deploy  [push]  6m 00s  https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
				"    1 ✓ build            1m 00s  wait 3s",
				"    2 ● migrate          1h 00m               → databases           after build",
				"    3 ✗ Deploy invoices  2m 05s  wait 1m 15s  → workers · invoices  after migrate",
			}, withoutColorCodes(linesOfRuns(out.String())))
		})

		t.Run("the line Live after shows Live after in bold and each reached environment in green", func(t *testing.T) {
			var out bytes.Buffer
			deploy := pipeline.Run{WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650", CreatedAt: started, StartedAt: started, EndedAt: started.Add(12 * time.Minute), Jobs: []pipeline.Job{
				{Name: "migrate", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(45 * time.Second), Environment: "databases"},
				{Name: "Deploy invoices", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(11*time.Minute + 42*time.Second), Environment: "workers", MatrixValues: "invoices"},
			}}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Equal(t, bold+"Live after"+reset+"  "+green+"databases"+reset+" 45s  "+green+"workers · invoices"+reset+" 11m 42s", lastLine(out.String()))
		})

		t.Run("the line Other runs on this SHA is in bold", func(t *testing.T) {
			var out bytes.Buffer
			triage := pipeline.Run{WorkflowName: "Triage", Event: "issue_comment", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/hpcsc/gh-pipeline/actions/runs/30433702", StartedAt: started, EndedAt: started.Add(12 * time.Second)}

			err := text.Write(&out, pipeline.Pipeline{Commit: commit, OtherRuns: []pipeline.Run{triage}}, now, text.TerminalColors)

			require.NoError(t, err)
			require.Contains(t, out.String(), "\n\n"+bold+"Other runs on this SHA"+reset+"\nGitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.\n")
		})
	})
}

func TestUpstreamMarks(t *testing.T) {
	t.Run("a run whose run name names its upstream run has the mark exact", func(t *testing.T) {
		deploy := pipeline.Run{WorkflowName: "Deploy", RunName: "Deploy after run 30433642", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, Rule: pipeline.NamedInRunName}

		require.Equal(t, []string{"exact"}, text.UpstreamMarks(deploy))
	})

	t.Run("a run of the rule ended last has the mark derived, also when its run name names a run that is not of the commit", func(t *testing.T) {
		deploy := pipeline.Run{WorkflowName: "Deploy", RunName: "Deploy after run 99", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, Rule: pipeline.EndedLast}

		require.Equal(t, []string{"derived"}, text.UpstreamMarks(deploy))
	})

	t.Run("a run of the rule earlier attempt has the mark derived, then the mark earlier attempt", func(t *testing.T) {
		notify := pipeline.Run{WorkflowName: "Notify", RunName: "Notify", Event: "workflow_run", Status: "completed", Conclusion: "skipped", Attempt: 1, Rule: pipeline.EarlierAttempt}

		require.Equal(t, []string{"derived", "earlier attempt"}, text.UpstreamMarks(notify))
	})

	t.Run("a workflow_run run with no upstream run has the mark upstream run not found", func(t *testing.T) {
		deploy := pipeline.Run{WorkflowName: "Deploy", RunName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "failure", Attempt: 2}

		require.Equal(t, []string{"upstream run not found"}, text.UpstreamMarks(deploy))
	})

	t.Run("a run with another event has no mark", func(t *testing.T) {
		for _, event := range []string{"push", "pull_request", "workflow_dispatch", "schedule"} {
			t.Run(event, func(t *testing.T) {
				ci := pipeline.Run{WorkflowName: "CI", RunName: "CI after run 30433642", Event: event, Status: "completed", Conclusion: "success", Attempt: 1}

				require.Empty(t, text.UpstreamMarks(ci))
			})
		}
	})
}

func firstLine(out string) string {
	line, _, _ := strings.Cut(out, "\n")
	return line
}

func lastLine(out string) string {
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	return lines[len(lines)-1]
}

func linesOfRuns(out string) []string {
	runs, _, _ := strings.Cut(strings.Join(linesUnderCommitLine(out), "\n"), "\n\n")
	return strings.Split(runs, "\n")
}

func linesUnderCommitLine(out string) []string {
	_, runs, _ := strings.Cut(out, "\n\n")
	return strings.Split(strings.TrimSuffix(runs, "\n"), "\n")
}

const (
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	red    = "\x1b[31m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	cyan   = "\x1b[36m"
	gray   = "\x1b[90m"
	reset  = "\x1b[0m"
)

var colorCode = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func withoutColorCodes(lines []string) []string {
	plain := make([]string, len(lines))
	for i, line := range lines {
		plain[i] = colorCode.ReplaceAllString(line, "")
	}
	return plain
}

type closedPipe struct{}

func (closedPipe) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}
