//go:build unit

package watch_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/document"
	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/cli/watch"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

// the clock of a synctest bubble starts at 2000-01-01 00:00 UTC
var start = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

const commitLine = "3f2a1c9  Add a retry to the payment client\n\n"

var (
	commit = pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}

	ciInProgress          = pipeline.Run{ID: 30433642, WorkflowName: "CI", Event: "push", Status: "in_progress", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433642", CreatedAt: start.Add(-3 * time.Minute), StartedAt: start.Add(-3 * time.Minute)}
	ciInProgressLine      = "● CI  [push]  3m 00s  https://github.com/octo-org/payments/actions/runs/30433642\n"
	ciSucceeded           = pipeline.Run{ID: 30433642, WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433642", CreatedAt: start.Add(-3 * time.Minute), StartedAt: start.Add(-3 * time.Minute), EndedAt: start.Add(-time.Minute)}
	ciSucceededLine       = "✓ CI  [push]  2m 00s  https://github.com/octo-org/payments/actions/runs/30433642\n"
	ciSucceededResultLine = "\n✓ success  First queued run to last job: 2m 00s\n"

	ciSucceededJustBefore     = pipeline.Run{ID: 30433642, WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433642", CreatedAt: start.Add(-3 * time.Minute), StartedAt: start.Add(-3 * time.Minute), EndedAt: start.Add(-5 * time.Second)}
	ciSucceededJustBeforeLine = "✓ CI  [push]  2m 55s  https://github.com/octo-org/payments/actions/runs/30433642\n"

	deploySucceeded     = pipeline.Run{ID: 30433650, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, Rule: pipeline.EndedLast, URL: "https://github.com/octo-org/payments/actions/runs/30433650", CreatedAt: start.Add(-50 * time.Second), StartedAt: start.Add(-50 * time.Second), EndedAt: start.Add(-10 * time.Second)}
	deploySucceededLine = "  └ ✓ Deploy  [workflow_run]  40s  derived  https://github.com/octo-org/payments/actions/runs/30433650\n"
	deployWaiting       = pipeline.Run{ID: 30433650, WorkflowName: "Deploy", Event: "workflow_run", Status: "waiting", Attempt: 1, Rule: pipeline.EndedLast, URL: "https://github.com/octo-org/payments/actions/runs/30433650", CreatedAt: start.Add(-50 * time.Second)}
	notifyInProgress    = pipeline.Run{ID: 30433677, WorkflowName: "Notify", Event: "workflow_run", Status: "in_progress", Attempt: 1, Rule: pipeline.EndedLast, URL: "https://github.com/octo-org/payments/actions/runs/30433677", CreatedAt: start.Add(-5 * time.Second), StartedAt: start.Add(-5 * time.Second)}
	triageInProgress    = pipeline.Run{ID: 30433702, WorkflowName: "Triage", Event: "issue_comment", Status: "in_progress", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433702", CreatedAt: start.Add(-5 * time.Second), StartedAt: start.Add(-5 * time.Second)}
)

func TestWatch(t *testing.T) {
	inProgress := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciInProgress}}
	succeeded := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciSucceeded}}

	t.Run("refresh", func(t *testing.T) {
		t.Run("reads at its start, and again 15 seconds after the end of each read, and not sooner", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}}}

				startWatch(t, read)

				synctest.Wait()
				require.Equal(t, []time.Duration{0}, read.startedAt())
				synctest.Sleep(15*time.Second - time.Nanosecond)
				require.Equal(t, []time.Duration{0}, read.startedAt())
				synctest.Sleep(time.Nanosecond)
				require.Equal(t, []time.Duration{0, 15 * time.Second}, read.startedAt())
				synctest.Sleep(15 * time.Second)
				require.Equal(t, []time.Duration{0, 15 * time.Second, 30 * time.Second}, read.startedAt())
			})
		})

		t.Run("a read that takes 20 seconds moves the next read to 15 seconds after its end, and no two reads overlap", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}}, took: 20 * time.Second}

				startWatch(t, read)

				synctest.Sleep(70 * time.Second)
				require.Equal(t, []time.Duration{0, 35 * time.Second, 70 * time.Second}, read.startedAt())
				require.Equal(t, 1, read.mostAtOnce())
			})
		})

		t.Run("a run that a later read gives under its upstream run is in the pipeline of that refresh", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ciWithDeploy := ciSucceeded
				ciWithDeploy.Downstream = []pipeline.Run{deploySucceeded}
				withDeploy := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciWithDeploy}}
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {pipeline: withDeploy}}}

				watching := startWatch(t, read)

				ended := watching.waitForEnd(t)
				require.Equal(t, withDeploy, ended.pipeline)
				require.Equal(t, commitLine+ciSucceededLine+deploySucceededLine+"\n✓ success  First queued run to last job: 2m 50s\n", watching.out.String())
			})
		})
	})

	t.Run("end", func(t *testing.T) {
		justBefore := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciSucceededJustBefore}}

		t.Run("ends after three refreshes in a row in which no run of the pipeline is queued or in progress, the first refresh included, gives its caller the pipeline of the last one, and reads no more", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: justBefore}}}

				watching := startWatch(t, read)

				require.Equal(t, ending{pipeline: justBefore, at: 30 * time.Second}, watching.waitForEnd(t))
				synctest.Sleep(time.Hour)
				require.Equal(t, []time.Duration{0, 15 * time.Second, 30 * time.Second}, read.startedAt())
			})
		})

		t.Run("a workflow_run run that a read gives within the row of three refreshes starts the row again, and the watch goes on with it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				deployQueued := pipeline.Run{ID: 30433650, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", Attempt: 1, Rule: pipeline.EndedLast, CreatedAt: start.Add(25 * time.Second)}
				deployEnded := pipeline.Run{ID: 30433650, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, Rule: pipeline.EndedLast, CreatedAt: start.Add(25 * time.Second), StartedAt: start.Add(26 * time.Second), EndedAt: start.Add(40 * time.Second)}
				withDeployEnded := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{withDownstream(ciSucceededJustBefore, deployEnded)}}
				read := &fakeRead{answers: []readAnswer{
					{pipeline: justBefore},
					{pipeline: justBefore},
					{pipeline: pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{withDownstream(ciSucceededJustBefore, deployQueued)}}},
					{pipeline: withDeployEnded},
				}}

				watching := startWatch(t, read)

				require.Equal(t, ending{pipeline: withDeployEnded, at: 75 * time.Second}, watching.waitForEnd(t))
				require.Equal(t, refreshesUntil(75*time.Second), read.startedAt())
			})
		})

		t.Run("a refresh that cannot reach GitHub starts the row again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ciReRun := pipeline.Run{ID: 30433642, WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 2, CreatedAt: start.Add(-3 * time.Minute), StartedAt: start.Add(10 * time.Second), EndedAt: start.Add(25 * time.Second)}
				reRun := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciReRun}}
				read := &fakeRead{answers: []readAnswer{{pipeline: justBefore}, {err: errors.New("github.com answered 502: Bad Gateway")}, {pipeline: reRun}}}

				watching := startWatch(t, read)

				require.Equal(t, ending{pipeline: reRun, at: time.Minute}, watching.waitForEnd(t))
				require.Equal(t, refreshesUntil(time.Minute), read.startedAt())
			})
		})

		t.Run("ends at once at the first refresh at which every run of the pipeline has completed and the end of the pipeline is more than one minute before, and not at a refresh at which it is one minute before", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: succeeded}}}

				watching := startWatch(t, read)

				require.Equal(t, ending{pipeline: succeeded, at: 15 * time.Second}, watching.waitForEnd(t))
				require.Equal(t, []time.Duration{0, 15 * time.Second}, read.startedAt())
			})
		})

		t.Run("ends at once at its first refresh when every run of the pipeline ended more than one minute before", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ciLongBefore := ciSucceeded
				ciLongBefore.EndedAt = start.Add(-time.Minute - time.Nanosecond)
				longBefore := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciLongBefore}}
				read := &fakeRead{answers: []readAnswer{{pipeline: longBefore}}}

				watching := startWatch(t, read)

				require.Equal(t, ending{pipeline: longBefore, at: 0}, watching.waitForEnd(t))
				require.Equal(t, []time.Duration{0}, read.startedAt())
			})
		})

		t.Run("while the commit has no run, the watch reads every 15 seconds up to 5 minutes from its start, then ends and writes that GitHub has no workflow run for it yet, with no result line", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				noRun := pipeline.Pipeline{Commit: commit}
				read := &fakeRead{answers: []readAnswer{{pipeline: noRun}}}

				watching := startWatch(t, read)

				require.Equal(t, ending{pipeline: noRun, at: 5 * time.Minute}, watching.waitForEnd(t))
				require.Equal(t, refreshesUntil(5*time.Minute), read.startedAt())
				require.Equal(t, commitLine+"GitHub has no workflow run for this commit yet.\n", watching.out.String())
			})
		})

		t.Run("a run that shows at the last refresh within the 5 minutes keeps the watch going", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var answers []readAnswer
				for range refreshesUntil(4*time.Minute + 45*time.Second) {
					answers = append(answers, readAnswer{pipeline: pipeline.Pipeline{Commit: commit}})
				}
				read := &fakeRead{answers: append(answers, readAnswer{pipeline: inProgress})}

				watching := startWatch(t, read)

				synctest.Sleep(time.Hour)
				require.False(t, watching.hasEnded())
			})
		})

		t.Run("a commit that came in one push with a newer commit ends the watch at once, at the first refresh that names that commit, and writes that commit with no result line", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				newer := pipeline.Commit{SHA: "9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c", Subject: "Log the retry of the payment client"}
				pushedWith := pipeline.Pipeline{Commit: commit, PushedWith: &newer}
				read := &fakeRead{answers: []readAnswer{{pipeline: pipeline.Pipeline{Commit: commit}}, {pipeline: pushedWith}}}

				watching := startWatch(t, read)

				require.Equal(t, ending{pipeline: pushedWith, at: 15 * time.Second}, watching.waitForEnd(t))
				require.Equal(t, commitLine+"This commit came in one push with a newer commit. GitHub ran the workflows of the push for the newer commit:\n"+
					"9b8c7d6  Log the retry of the payment client\n", watching.out.String())
			})
		})

		going := map[string]pipeline.Run{
			"a run that waits for an approval under its upstream run": withDownstream(ciSucceeded, deployWaiting),
			"a run in progress two levels under the top":              withDownstream(ciSucceeded, withDownstream(deploySucceeded, notifyInProgress)),
		}
		for name, run := range going {
			t.Run(name+" keeps the watch going", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					read := &fakeRead{answers: []readAnswer{{pipeline: pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}}}}

					watching := startWatch(t, read)

					synctest.Sleep(time.Hour)
					require.False(t, watching.hasEnded())
					require.Len(t, read.startedAt(), 241)
				})
			})
		}

		t.Run("an other run on this SHA in progress does not keep the watch going", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				withTriage := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciSucceededJustBefore}, OtherRuns: []pipeline.Run{triageInProgress}}
				read := &fakeRead{answers: []readAnswer{{pipeline: withTriage}}}

				watching := startWatch(t, read)

				require.Equal(t, ending{pipeline: withTriage, at: 30 * time.Second}, watching.waitForEnd(t))
			})
		})

		t.Run("an other run on this SHA does not end the wait for the first run", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				triageSucceeded := pipeline.Run{ID: 30433702, WorkflowName: "Triage", Event: "issue_comment", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: start.Add(-time.Hour), StartedAt: start.Add(-time.Hour), EndedAt: start.Add(-time.Hour + time.Minute)}
				onlyTriage := pipeline.Pipeline{Commit: commit, OtherRuns: []pipeline.Run{triageSucceeded}}
				read := &fakeRead{answers: []readAnswer{{pipeline: onlyTriage}}}

				watching := startWatch(t, read)

				require.Equal(t, ending{pipeline: onlyTriage, at: 5 * time.Minute}, watching.waitForEnd(t))
			})
		})
	})

	t.Run("output outside a terminal", func(t *testing.T) {
		t.Run("writes nothing until the pipeline ends, then the pipeline of the last refresh once with the result line under it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {pipeline: succeeded}}}

				watching := startWatch(t, read)

				synctest.Wait()
				require.Empty(t, watching.out.String())
				watching.waitForEnd(t)
				require.Equal(t, commitLine+ciSucceededLine+ciSucceededResultLine, watching.out.String())
				require.Empty(t, watching.errOut.String())
			})
		})

		t.Run("a writer that fails gives its error", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: succeeded}}}
				ctx, stop := context.WithCancel(t.Context())
				defer stop()

				_, err := watch.OutsideTerminal(read.read, closedPipe{}, io.Discard).Run(ctx)

				require.ErrorIs(t, err, io.ErrClosedPipe)
			})
		})

		t.Run("a writer that fails at the end of a watch of a commit with no run gives its error", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				newer := pipeline.Commit{SHA: "9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c", Subject: "Log the retry of the payment client"}
				read := &fakeRead{answers: []readAnswer{{pipeline: pipeline.Pipeline{Commit: commit, PushedWith: &newer}}}}
				ctx, stop := context.WithCancel(t.Context())
				defer stop()

				_, err := watch.OutsideTerminal(read.read, closedPipe{}, io.Discard).Run(ctx)

				require.ErrorIs(t, err, io.ErrClosedPipe)
			})
		})

		t.Run("a writer that fails at the result line gives its error", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: succeeded}}}
				ctx, stop := context.WithCancel(t.Context())
				defer stop()

				_, err := watch.OutsideTerminal(read.read, &closedAfterFirstWrite{}, io.Discard).Run(ctx)

				require.ErrorIs(t, err, io.ErrClosedPipe)
			})
		})

		t.Run("a writer that fails after an answer that ends the watch gives the error of the answer and the error of the writer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				notFound := fmt.Errorf("the repository octo-org/payments on github.com %w, or the token cannot read it", github.ErrNotFound)
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {err: notFound}}}
				ctx, stop := context.WithCancel(t.Context())
				defer stop()

				_, err := watch.OutsideTerminal(read.read, closedPipe{}, io.Discard).Run(ctx)

				require.ErrorIs(t, err, github.ErrNotFound)
				require.ErrorIs(t, err, io.ErrClosedPipe)
			})
		})
	})

	t.Run("output as JSON", func(t *testing.T) {
		ciWithPath := ciSucceeded
		ciWithPath.WorkflowPath = ".github/workflows/ci.yml"
		succeededWithPath := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciWithPath}}
		const succeededDocument = `{
  "pullRequest": null,
  "commit": {
    "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "subject": "Add a retry to the payment client"
  },
  "pushedWith": null,
  "runs": [
    {
      "id": 30433642,
      "workflowName": "CI",
      "workflowPath": ".github/workflows/ci.yml",
      "event": "push",
      "status": "completed",
      "conclusion": "success",
      "attempt": 1,
      "url": "https://github.com/octo-org/payments/actions/runs/30433642",
      "createdAt": "1999-12-31T23:57:00Z",
      "startedAt": "1999-12-31T23:57:00Z",
      "endedAt": "1999-12-31T23:59:00Z",
      "upstream": null,
      "jobs": []
    }
  ],
  "otherRuns": []
}
`

		t.Run("writes nothing until the pipeline ends, then only the document of the pipeline of the last refresh once, with no result line and no control sequence of a terminal, and gives its caller that pipeline", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {pipeline: succeededWithPath}}}

				watching := startWatchAsJSON(t, read, document.Filter{})

				synctest.Wait()
				require.Empty(t, watching.out.String())
				require.Equal(t, ending{pipeline: succeededWithPath, at: 15 * time.Second}, watching.waitForEnd(t))
				require.Equal(t, succeededDocument, watching.out.String())
				require.Empty(t, watching.errOut.String())
			})
		})

		t.Run("a watch of a commit with no run ends after 5 minutes with the document of its last refresh, with no run", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				noRun := pipeline.Pipeline{Commit: commit}
				read := &fakeRead{answers: []readAnswer{{pipeline: noRun}}}

				watching := startWatchAsJSON(t, read, document.Filter{})

				require.Equal(t, ending{pipeline: noRun, at: 5 * time.Minute}, watching.waitForEnd(t))
				require.Equal(t, `{
  "pullRequest": null,
  "commit": {
    "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "subject": "Add a retry to the payment client"
  },
  "pushedWith": null,
  "runs": [],
  "otherRuns": []
}
`, watching.out.String())
			})
		})

		t.Run("a watch of a commit that came in one push with a newer commit ends at the first refresh that names that commit, with the document that names it in pushedWith", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				newer := pipeline.Commit{SHA: "9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c", Subject: "Log the retry of the payment client"}
				pushedWith := pipeline.Pipeline{Commit: commit, PushedWith: &newer}
				read := &fakeRead{answers: []readAnswer{{pipeline: pipeline.Pipeline{Commit: commit}}, {pipeline: pushedWith}}}

				watching := startWatchAsJSON(t, read, document.Filter{})

				require.Equal(t, ending{pipeline: pushedWith, at: 15 * time.Second}, watching.waitForEnd(t))
				require.Equal(t, `{
  "pullRequest": null,
  "commit": {
    "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "subject": "Add a retry to the payment client"
  },
  "pushedWith": {
    "sha": "9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c",
    "subject": "Log the retry of the payment client"
  },
  "runs": [],
  "otherRuns": []
}
`, watching.out.String())
			})
		})

		t.Run("a refresh that cannot reach GitHub writes its line to the error output at once and nothing to the output", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				unreachable := errors.New("github.com answered 502: Bad Gateway")
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {err: unreachable}, {pipeline: succeededWithPath}}}

				watching := startWatchAsJSON(t, read, document.Filter{})

				synctest.Sleep(15 * time.Second)
				synctest.Wait()
				require.Equal(t, start.Add(15*time.Second).Local().Format("15:04:05")+"  the refresh cannot reach GitHub: github.com answered 502: Bad Gateway; the next refresh tries again in 15s\n", watching.errOut.String())
				require.Empty(t, watching.out.String())
				watching.waitForEnd(t)
				require.Equal(t, succeededDocument, watching.out.String())
			})
		})

		t.Run("an interrupt after a refresh that read the pipeline writes no document, and says that the watch stopped before the pipeline ended", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}}}
				watching := startWatchAsJSON(t, read, document.Filter{})
				synctest.Sleep(20 * time.Second)

				watching.stop()

				ended := watching.waitForEnd(t)
				require.EqualError(t, ended.err, "the watch stopped before the pipeline ended")
				require.Equal(t, inProgress, ended.pipeline)
				require.Empty(t, watching.out.String())
				require.Empty(t, watching.errOut.String())
			})
		})

		t.Run("an answer that ends the watch after a refresh that read the pipeline writes no document, and gives the error of the answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				notFound := fmt.Errorf("the repository octo-org/payments on github.com %w, or the token cannot read it", github.ErrNotFound)
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {err: notFound}}}

				watching := startWatchAsJSON(t, read, document.Filter{})

				ended := watching.waitForEnd(t)
				require.ErrorIs(t, ended.err, github.ErrNotFound)
				require.Equal(t, inProgress, ended.pipeline)
				require.Empty(t, watching.out.String())
				require.Empty(t, watching.errOut.String())
			})
		})

		t.Run("a writer that fails at the end gives its error", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: succeeded}}}
				ctx, stop := context.WithCancel(t.Context())
				defer stop()

				_, err := watch.AsJSON(read.read, document.Filter{}, closedPipe{}, io.Discard).Run(ctx)

				require.ErrorIs(t, err, io.ErrClosedPipe)
			})
		})

		t.Run("with a jq filter, writes nothing until the pipeline ends, then the filtered text of the pipeline of the last refresh once, with no result line, and gives its caller that pipeline", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {pipeline: succeededWithPath}}}

				watching := startWatchAsJSON(t, read, jqFilter(t, `.runs[] | "\(.workflowName) \(.status)"`))

				synctest.Wait()
				require.Empty(t, watching.out.String())
				require.Equal(t, ending{pipeline: succeededWithPath, at: 15 * time.Second}, watching.waitForEnd(t))
				require.Equal(t, "CI completed\n", watching.out.String())
				require.Empty(t, watching.errOut.String())
			})
		})

		t.Run("a filter that fails on the document at the end writes nothing, and gives its error to the caller with the pipeline of the last refresh", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {pipeline: succeededWithPath}}}

				watching := startWatchAsJSON(t, read, jqFilter(t, `.commit.sha, .runs.id`))

				ended := watching.waitForEnd(t)
				require.ErrorContains(t, ended.err, "the jq expression of --jq failed on the document: ")
				require.Equal(t, succeededWithPath, ended.pipeline)
				require.Empty(t, watching.out.String())
			})
		})
	})

	t.Run("output in a terminal", func(t *testing.T) {
		const (
			enterAlternateScreen = "\x1b[?1049h\x1b[?7l"
			leaveAlternateScreen = "\x1b[?7h\x1b[?1049l"
			topLeft              = "\x1b[H"
			eraseLine            = "\x1b[2K"
			eraseToScreenEnd     = "\x1b[J"
		)
		drawn := func(lines ...string) string {
			screen := topLeft
			for _, line := range lines {
				screen += eraseLine + line + "\n"
			}
			return screen + eraseToScreenEnd
		}
		commitLines := []string{"3f2a1c9  Add a retry to the payment client", ""}
		ciAt := func(runTime string) string {
			return "● CI  [push]  " + runTime + "  https://github.com/octo-org/payments/actions/runs/30433642"
		}
		unreachable := errors.New("github.com answered 502: Bad Gateway")
		unreachableLine := func(at time.Time) string {
			return at.Local().Format("15:04:05") + "  the refresh cannot reach GitHub: github.com answered 502: Bad Gateway; the next refresh tries again in 15s"
		}

		t.Run("each refresh is drawn on the alternate screen with the wrap of long lines off, so a line wider than the screen takes one row, from its top left, with each line erased before it is drawn and the screen erased below the pipeline", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}}}

				watching := startWatchInTerminal(t, read)

				synctest.Wait()
				first := enterAlternateScreen + drawn(append(commitLines, ciAt("3m 00s"))...)
				require.Equal(t, first, watching.out.String())
				synctest.Sleep(15 * time.Second)
				require.Equal(t, first+drawn(append(commitLines, ciAt("3m 15s"))...), watching.out.String())
			})
		})

		t.Run("with the terminal colors, each refresh draws the pipeline in color", func(t *testing.T) {
			const (
				bold   = "\x1b[1m"
				dim    = "\x1b[2m"
				yellow = "\x1b[33m"
				reset  = "\x1b[0m"
			)
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}}}
				colored := &watching{ended: make(chan ending, 1)}

				colored.start(t, watch.InTerminal(read.read, &colored.out, text.TerminalColors))

				synctest.Wait()
				require.Equal(t, enterAlternateScreen+drawn(
					yellow+"3f2a1c9"+reset+"  "+bold+"Add a retry to the payment client"+reset,
					"",
					yellow+"●"+reset+" "+bold+"CI"+reset+"  "+dim+"[push]"+reset+"  "+yellow+"3m 00s"+reset+"  "+dim+"https://github.com/octo-org/payments/actions/runs/30433642"+reset,
				), colored.out.String())
			})
		})

		t.Run("a refresh that cannot reach GitHub keeps the pipeline of the last refresh that read it on the screen with the line of the error under it, and the next refresh that reads replaces both", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {err: unreachable}, {pipeline: inProgress}}}

				watching := startWatchInTerminal(t, read)

				synctest.Sleep(30 * time.Second)
				require.Equal(t, enterAlternateScreen+
					drawn(append(commitLines, ciAt("3m 00s"))...)+
					drawn(append(commitLines, ciAt("3m 00s"), unreachableLine(start.Add(15*time.Second)))...)+
					drawn(append(commitLines, ciAt("3m 30s"))...), watching.out.String())
			})
		})

		t.Run("a refresh that cannot reach GitHub before any refresh read draws only the line of the error", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{err: unreachable}}}

				watching := startWatchInTerminal(t, read)

				synctest.Wait()
				require.Equal(t, enterAlternateScreen+drawn(unreachableLine(start)), watching.out.String())
			})
		})

		t.Run("when the pipeline ends, the watch leaves the alternate screen, then writes the pipeline of the last refresh once on the normal screen with the result line under it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {pipeline: succeeded}}}

				watching := startWatchInTerminal(t, read)

				watching.waitForEnd(t)
				require.Equal(t, enterAlternateScreen+drawn(append(commitLines, ciAt("3m 00s"))...)+leaveAlternateScreen+commitLine+ciSucceededLine+ciSucceededResultLine, watching.out.String())
			})
		})

		t.Run("at an answer that ends the watch, the watch leaves the alternate screen, then writes the pipeline of the last refresh that read it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				notFound := fmt.Errorf("the repository octo-org/payments on github.com %w, or the token cannot read it", github.ErrNotFound)
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {err: notFound}}}

				watching := startWatchInTerminal(t, read)

				require.ErrorIs(t, watching.waitForEnd(t).err, github.ErrNotFound)
				require.Equal(t, enterAlternateScreen+drawn(append(commitLines, ciAt("3m 00s"))...)+leaveAlternateScreen+commitLine+ciInProgressLine, watching.out.String())
			})
		})

		interrupts := []struct {
			name    string
			answers []readAnswer
			drawn   string
			last    string
		}{
			{
				name:    "during a wait",
				answers: []readAnswer{{pipeline: inProgress}},
				drawn:   drawn(append(commitLines, ciAt("3m 00s"))...) + drawn(append(commitLines, ciAt("3m 15s"))...),
				last:    ciAt("3m 15s") + "\n",
			},
			{
				name:    "during a read",
				answers: []readAnswer{{pipeline: inProgress}, {untilInterrupt: true}},
				drawn:   drawn(append(commitLines, ciAt("3m 00s"))...),
				last:    ciInProgressLine,
			},
		}
		for _, interrupt := range interrupts {
			t.Run("at an interrupt "+interrupt.name+", the watch leaves the alternate screen, then writes the pipeline of the last refresh that read it", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					read := &fakeRead{answers: interrupt.answers}
					watching := startWatchInTerminal(t, read)
					synctest.Sleep(20 * time.Second)

					watching.stop()

					require.EqualError(t, watching.waitForEnd(t).err, "the watch stopped before the pipeline ended")
					require.Equal(t, enterAlternateScreen+interrupt.drawn+leaveAlternateScreen+commitLine+interrupt.last, watching.out.String())
				})
			})
		}

		t.Run("at an interrupt after a refresh in which every run completed, the watch leaves the alternate screen, then writes the pipeline of that refresh with no result line", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciSucceededJustBefore}}}}}
				watching := startWatchInTerminal(t, read)
				synctest.Sleep(5 * time.Second)

				watching.stop()

				require.EqualError(t, watching.waitForEnd(t).err, "the watch stopped before the pipeline ended")
				require.Equal(t, enterAlternateScreen+
					drawn(append(commitLines, "✓ CI  [push]  2m 55s  https://github.com/octo-org/payments/actions/runs/30433642")...)+
					leaveAlternateScreen+commitLine+ciSucceededJustBeforeLine, watching.out.String())
			})
		})

		t.Run("a first read that fails with an answer that ends the watch leaves the alternate screen and writes no pipeline", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{err: fmt.Errorf("github.com %w: Bad credentials", github.ErrTokenRefused)}}}

				watching := startWatchInTerminal(t, read)

				watching.waitForEnd(t)
				require.Equal(t, enterAlternateScreen+leaveAlternateScreen, watching.out.String())
			})
		})

	})

	t.Run("refresh that cannot reach GitHub", func(t *testing.T) {
		unreachable := map[string]error{
			"an error of the connection": &url.Error{Op: "Get", URL: "https://api.github.com/repos/octo-org/payments/actions/runs", Err: errors.New("dial tcp 140.82.112.6:443: connect: connection refused")},
			"a timeout":                  &url.Error{Op: "Get", URL: "https://api.github.com/repos/octo-org/payments/actions/runs", Err: context.DeadlineExceeded},
			"an answer 502":              errors.New("github.com answered 502: Bad Gateway"),
			"an answer 422":              errors.New("github.com answered 422: Validation Failed"),
		}
		for name, err := range unreachable {
			t.Run(name+" writes one line with the time and the error to the standard error at once, and the next refresh tries again 15 seconds later", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					read := &fakeRead{answers: []readAnswer{{err: err}, {pipeline: succeeded}}}

					watching := startWatch(t, read)

					synctest.Wait()
					require.Equal(t, fmt.Sprintf("%s  the refresh cannot reach GitHub: %s; the next refresh tries again in 15s\n", time.Now().Format("15:04:05"), err), watching.errOut.String())
					synctest.Sleep(15*time.Second - time.Nanosecond)
					require.Equal(t, []time.Duration{0}, read.startedAt())
					require.Equal(t, ending{pipeline: succeeded, at: 15 * time.Second}, watching.waitForEnd(t))
					require.Equal(t, commitLine+ciSucceededLine+ciSucceededResultLine, watching.out.String())
				})
			})
		}

		t.Run("the pipeline of the last refresh that read it stays the pipeline of the watch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {err: errors.New("github.com answered 503: Service Unavailable")}}}
				watching := startWatch(t, read)
				synctest.Sleep(30 * time.Second)

				watching.stop()

				ended := watching.waitForEnd(t)
				require.Equal(t, inProgress, ended.pipeline)
				require.Equal(t, commitLine+ciInProgressLine, watching.out.String())
			})
		})
	})

	t.Run("answer that ends the watch", func(t *testing.T) {
		rateLimit := &github.RateLimitRefusal{Until: start.Add(20 * time.Minute)}
		ending := map[string]error{
			"a token that GitHub refuses": fmt.Errorf("github.com %w: Bad credentials", github.ErrTokenRefused),
			"an answer 403":               fmt.Errorf("github.com %w: Resource not accessible by personal access token", github.ErrForbidden),
			"an answer 404":               fmt.Errorf("the repository octo-org/payments on github.com %w, or the token cannot read it", github.ErrNotFound),
			"a rate limit":                fmt.Errorf("read the runs: %w", rateLimit),
		}
		for name, err := range ending {
			t.Run(name+" ends the watch with its error, writes the pipeline of the last refresh that read it, and reads no more", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {err: err}}}

					watching := startWatch(t, read)

					synctest.Sleep(15 * time.Second)
					ended := watching.waitForEnd(t)
					require.ErrorIs(t, ended.err, err)
					require.Equal(t, commitLine+ciInProgressLine, watching.out.String())
					require.Empty(t, watching.errOut.String())
					synctest.Sleep(time.Hour)
					require.Len(t, read.startedAt(), 2)
				})
			})
		}

		t.Run("an answer that ends the watch after a refresh in which no run is queued or in progress writes no result line", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				notFound := fmt.Errorf("the repository octo-org/payments on github.com %w, or the token cannot read it", github.ErrNotFound)
				read := &fakeRead{answers: []readAnswer{{pipeline: pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciSucceededJustBefore}}}, {err: notFound}}}

				watching := startWatch(t, read)

				require.ErrorIs(t, watching.waitForEnd(t).err, github.ErrNotFound)
				require.Equal(t, commitLine+ciSucceededJustBeforeLine, watching.out.String())
			})
		})

		firstReads := map[string]error{
			"an answer 404": fmt.Errorf("the repository octo-org/payments on github.com %w, or the token cannot read it", github.ErrNotFound),
			"a rate limit":  fmt.Errorf("read the runs: %w", rateLimit),
		}
		for name, err := range firstReads {
			t.Run(name+" that ends the watch at its first read writes no pipeline", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					read := &fakeRead{answers: []readAnswer{{err: err}}}

					watching := startWatch(t, read)

					ended := watching.waitForEnd(t)
					require.ErrorIs(t, ended.err, err)
					require.Equal(t, pipeline.Pipeline{}, ended.pipeline)
					require.Empty(t, watching.out.String())
				})
			})
		}
	})

	t.Run("interrupt", func(t *testing.T) {
		t.Run("during a wait ends the watch at once, writes the pipeline of the last refresh as at the time of its read, and says that the watch stopped before the pipeline ended", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}}}
				watching := startWatch(t, read)
				synctest.Sleep(10 * time.Second)

				watching.stop()

				ended := watching.waitForEnd(t)
				require.Equal(t, 10*time.Second, ended.at)
				require.EqualError(t, ended.err, "the watch stopped before the pipeline ended")
				require.Equal(t, inProgress, ended.pipeline)
				require.Equal(t, commitLine+ciInProgressLine, watching.out.String())
				require.Equal(t, []time.Duration{0}, read.startedAt())
			})
		})

		t.Run("during a read ends the watch at once, writes the pipeline of the last refresh that read it, and says that the watch stopped before the pipeline ended", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: inProgress}, {untilInterrupt: true}}}
				watching := startWatch(t, read)
				synctest.Sleep(20 * time.Second)

				watching.stop()

				ended := watching.waitForEnd(t)
				require.Equal(t, 20*time.Second, ended.at)
				require.EqualError(t, ended.err, "the watch stopped before the pipeline ended")
				require.Equal(t, commitLine+ciInProgressLine, watching.out.String())
				require.Empty(t, watching.errOut.String())
			})
		})

		t.Run("after a refresh in which no run is queued or in progress writes no result line", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{pipeline: pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciSucceededJustBefore}}}}}
				watching := startWatch(t, read)
				synctest.Sleep(20 * time.Second)

				watching.stop()

				require.EqualError(t, watching.waitForEnd(t).err, "the watch stopped before the pipeline ended")
				require.Equal(t, commitLine+ciSucceededJustBeforeLine, watching.out.String())
			})
		})

		t.Run("during the first read writes no pipeline", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				read := &fakeRead{answers: []readAnswer{{untilInterrupt: true}}}
				watching := startWatch(t, read)
				synctest.Wait()

				watching.stop()

				ended := watching.waitForEnd(t)
				require.EqualError(t, ended.err, "the watch stopped before the pipeline ended")
				require.Empty(t, watching.out.String())
			})
		})
	})
}

func withDownstream(run pipeline.Run, downstream ...pipeline.Run) pipeline.Run {
	run.Downstream = downstream
	return run
}

type readAnswer struct {
	pipeline       pipeline.Pipeline
	err            error
	untilInterrupt bool
}

type fakeRead struct {
	answers []readAnswer
	took    time.Duration

	mu      sync.Mutex
	started []time.Duration
	reading int
	most    int
}

func (f *fakeRead) read(ctx context.Context) (pipeline.Pipeline, error) {
	f.mu.Lock()
	if len(f.started) == 10000 {
		panic("the watch reads again with no wait")
	}
	answer := f.answers[min(len(f.started), len(f.answers)-1)]
	f.started = append(f.started, time.Since(start))
	f.reading++
	f.most = max(f.most, f.reading)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.reading--
		f.mu.Unlock()
	}()

	took := time.After(f.took)
	if answer.untilInterrupt {
		took = nil
	}
	select {
	case <-ctx.Done():
		return pipeline.Pipeline{}, ctx.Err()
	case <-took:
		return answer.pipeline, answer.err
	}
}

func (f *fakeRead) startedAt() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.started
}

func (f *fakeRead) mostAtOnce() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.most
}

type ending struct {
	pipeline pipeline.Pipeline
	err      error
	at       time.Duration
}

type watching struct {
	out, errOut lockedBuffer
	stop        context.CancelFunc
	ended       chan ending
}

func startWatch(t *testing.T, read *fakeRead) *watching {
	w := &watching{ended: make(chan ending, 1)}
	w.start(t, watch.OutsideTerminal(read.read, &w.out, &w.errOut))
	return w
}

func startWatchInTerminal(t *testing.T, read *fakeRead) *watching {
	w := &watching{ended: make(chan ending, 1)}
	w.start(t, watch.InTerminal(read.read, &w.out, text.NoColors))
	return w
}

func startWatchAsJSON(t *testing.T, read *fakeRead, filter document.Filter) *watching {
	w := &watching{ended: make(chan ending, 1)}
	w.start(t, watch.AsJSON(read.read, filter, &w.out, &w.errOut))
	return w
}

func jqFilter(t *testing.T, expression string) document.Filter {
	t.Helper()
	filter, err := document.JQFilter(expression, nil)
	require.NoError(t, err)
	return filter
}

func (w *watching) start(t *testing.T, running *watch.Watch) {
	ctx, stop := context.WithCancel(t.Context())
	w.stop = stop
	go func() {
		p, err := running.Run(ctx)
		w.ended <- ending{pipeline: p, err: err, at: time.Since(start)}
	}()
	t.Cleanup(stop)
}

func (w *watching) waitForEnd(t *testing.T) ending {
	t.Helper()
	select {
	case ended := <-w.ended:
		w.ended <- ended
		return ended
	case <-time.After(24 * time.Hour):
		require.FailNow(t, "the watch did not end in a day")
		return ending{}
	}
}

func (w *watching) hasEnded() bool {
	select {
	case ended := <-w.ended:
		w.ended <- ended
		return true
	default:
		return false
	}
}

type lockedBuffer struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}

func refreshesUntil(last time.Duration) []time.Duration {
	var refreshes []time.Duration
	for at := time.Duration(0); at <= last; at += 15 * time.Second {
		refreshes = append(refreshes, at)
	}
	return refreshes
}

type closedPipe struct{}

func (closedPipe) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

type closedAfterFirstWrite struct {
	wrote bool
}

func (c *closedAfterFirstWrite) Write(p []byte) (int, error) {
	if c.wrote {
		return 0, io.ErrClosedPipe
	}
	c.wrote = true
	return len(p), nil
}
