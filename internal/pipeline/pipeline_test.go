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

		t.Run("a commit with no runs keeps the newer commit that it came in one push with", func(t *testing.T) {
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client"}

			built := pipeline.New(logRetry, nil, &commit)

			require.Equal(t, pipeline.Pipeline{Commit: logRetry, PushedWith: &commit}, built)
		})

		t.Run("a workflow_run run goes under the candidate that ended last at or before GitHub created it, with the rule ended last", func(t *testing.T) {
			lint := pipeline.Run{ID: 11, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(2 * time.Minute)}
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI", "Lint"}}

			built := pipeline.New(commit, []pipeline.Run{deploy, ci, lint}, nil)

			require.Equal(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
				lint,
				withDownstream(ci, withRule(deploy, pipeline.EndedLast)),
			}}, built)
		})

		t.Run("when no candidate ended at or before GitHub created the run, the run goes under the candidate with an attempt above 1 that GitHub created last before it, with the rule earlier attempt", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", Attempt: 2, CreatedAt: pushed, EndedAt: pushed.Add(40 * time.Minute)}
			build := pipeline.Run{ID: 14, WorkflowName: "Build", Event: "push", Status: "completed", Attempt: 2, CreatedAt: pushed.Add(10 * time.Second), EndedAt: pushed.Add(41 * time.Minute)}
			lint := pipeline.Run{ID: 23, WorkflowName: "Lint", Event: "push", Status: "completed", Attempt: 1, CreatedAt: pushed.Add(20 * time.Second), EndedAt: pushed.Add(42 * time.Minute)}
			deploy := pipeline.Run{ID: 24, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", CreatedAt: pushed.Add(7 * time.Minute), EndedAt: pushed.Add(7*time.Minute + 2*time.Second), UpstreamWorkflows: []string{"CI", "Build", "Lint"}}

			built := pipeline.New(commit, []pipeline.Run{deploy, lint, build, ci}, nil)

			require.Equal(t, []pipeline.Run{
				ci,
				withDownstream(build, withRule(deploy, pipeline.EarlierAttempt)),
				lint,
			}, built.Runs)
		})

		t.Run("a run whose candidates all ended after GitHub created it, all at attempt 1, has no upstream run and stays at the top level", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", Attempt: 1, CreatedAt: pushed, EndedAt: pushed.Add(40 * time.Minute)}
			deploy := pipeline.Run{ID: 24, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", CreatedAt: pushed.Add(7 * time.Minute), EndedAt: pushed.Add(7*time.Minute + 2*time.Second), UpstreamWorkflows: []string{"CI"}}

			built := pipeline.New(commit, []pipeline.Run{ci, deploy}, nil)

			require.Equal(t, []pipeline.Run{ci, deploy}, built.Runs)
		})

		t.Run("a candidate that ended at or before GitHub created the run is the upstream run, also when another candidate has an attempt above 1", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", Attempt: 1, CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
			build := pipeline.Run{ID: 14, WorkflowName: "Build", Event: "push", Status: "completed", Attempt: 2, CreatedAt: pushed.Add(10 * time.Second), EndedAt: pushed.Add(41 * time.Minute)}
			deploy := pipeline.Run{ID: 24, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(7 * time.Minute), UpstreamWorkflows: []string{"CI", "Build"}}

			built := pipeline.New(commit, []pipeline.Run{ci, build, deploy}, nil)

			require.Equal(t, []pipeline.Run{
				withDownstream(ci, withRule(deploy, pipeline.EndedLast)),
				build,
			}, built.Runs)
		})

		t.Run("a candidate with an attempt above 1 that GitHub created after the run is not its upstream run", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", Attempt: 2, CreatedAt: pushed, EndedAt: pushed.Add(40 * time.Minute)}
			deploy := pipeline.Run{ID: 24, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", CreatedAt: pushed.Add(7 * time.Minute), EndedAt: pushed.Add(7*time.Minute + 2*time.Second), UpstreamWorkflows: []string{"CI", "Lint"}}
			lint := pipeline.Run{ID: 25, WorkflowName: "Lint", Event: "push", Status: "completed", Attempt: 2, CreatedAt: pushed.Add(8 * time.Minute), EndedAt: pushed.Add(30 * time.Minute)}

			built := pipeline.New(commit, []pipeline.Run{lint, deploy, ci}, nil)

			require.Equal(t, []pipeline.Run{
				withDownstream(ci, withRule(deploy, pipeline.EarlierAttempt)),
				lint,
			}, built.Runs)
		})

		t.Run("a candidate that ended after GitHub created the run is not its upstream run", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
			build := pipeline.Run{ID: 14, WorkflowName: "Build", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(7 * time.Minute)}
			deploy := pipeline.Run{ID: 15, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6*time.Minute + 30*time.Second), UpstreamWorkflows: []string{"CI", "Build"}}

			built := pipeline.New(commit, []pipeline.Run{ci, build, deploy}, nil)

			require.Equal(t, []pipeline.Run{
				withDownstream(ci, withRule(deploy, pipeline.EndedLast)),
				build,
			}, built.Runs)
		})

		t.Run("a completed run whose workflow is not in the upstream workflows of the run is not its upstream run", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute)}
			codeQL := pipeline.Run{ID: 16, WorkflowName: "CodeQL", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
			deploy := pipeline.Run{ID: 17, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI"}}

			built := pipeline.New(commit, []pipeline.Run{ci, codeQL, deploy}, nil)

			require.Equal(t, []pipeline.Run{
				withDownstream(ci, withRule(deploy, pipeline.EndedLast)),
				codeQL,
			}, built.Runs)
		})

		t.Run("a run that is not completed is not an upstream run", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "in_progress", CreatedAt: pushed}
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI"}}

			built := pipeline.New(commit, []pipeline.Run{ci, deploy}, nil)

			require.Equal(t, []pipeline.Run{ci, deploy}, built.Runs)
		})

		t.Run("only a run with the event workflow_run gets an upstream run", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
			release := pipeline.Run{ID: 18, WorkflowName: "Release", Event: "workflow_dispatch", Status: "queued", CreatedAt: pushed.Add(7 * time.Minute), UpstreamWorkflows: []string{"CI"}}

			built := pipeline.New(commit, []pipeline.Run{ci, release}, nil)

			require.Equal(t, []pipeline.Run{ci, release}, built.Runs)
		})

		t.Run("a workflow_run run with no upstream run on the commit stays with the runs at the top level", func(t *testing.T) {
			lint := pipeline.Run{ID: 11, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(2 * time.Minute)}
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI"}}

			built := pipeline.New(commit, []pipeline.Run{deploy, lint}, nil)

			require.Equal(t, []pipeline.Run{lint, deploy}, built.Runs)
		})

		t.Run("a chain of CI, then Deploy, then Notify gives CI at the top level, Deploy under CI and Notify under Deploy", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", CreatedAt: pushed.Add(6 * time.Minute), EndedAt: pushed.Add(13*time.Minute + 30*time.Second), UpstreamWorkflows: []string{"CI"}}
			notify := pipeline.Run{ID: 19, WorkflowName: "Notify", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(13*time.Minute + 30*time.Second), UpstreamWorkflows: []string{"CI", "Deploy"}}

			built := pipeline.New(commit, []pipeline.Run{notify, deploy, ci}, nil)

			require.Equal(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
				withDownstream(ci,
					withDownstream(withRule(deploy, pipeline.EndedLast),
						withRule(notify, pipeline.EndedLast))),
			}}, built)
		})

		t.Run("the runs at the top level, and the downstream runs of each run, come out in the order in which GitHub created them", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
			codeQL := pipeline.Run{ID: 16, WorkflowName: "CodeQL", Event: "push", Status: "completed", CreatedAt: pushed.Add(time.Second), EndedAt: pushed.Add(9 * time.Minute)}
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI"}}
			docs := pipeline.Run{ID: 20, WorkflowName: "Docs", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6*time.Minute + 10*time.Second), UpstreamWorkflows: []string{"CI"}}

			built := pipeline.New(commit, []pipeline.Run{docs, codeQL, deploy, ci}, nil)

			require.Equal(t, []pipeline.Run{
				withDownstream(ci, withRule(deploy, pipeline.EndedLast), withRule(docs, pipeline.EndedLast)),
				codeQL,
			}, built.Runs)
		})

		t.Run("of two candidates that ended at the same time, the one that GitHub created last is the upstream run, in whatever order the runs come", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
			lint := pipeline.Run{ID: 21, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed.Add(10 * time.Second), EndedAt: pushed.Add(6 * time.Minute)}
			deploy := pipeline.Run{ID: 22, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI", "Lint"}}

			orders := map[string][]pipeline.Run{
				"in the order of creation":         {ci, lint, deploy},
				"in the reverse order of creation": {deploy, lint, ci},
			}
			for order, runs := range orders {
				t.Run(order, func(t *testing.T) {
					built := pipeline.New(commit, runs, nil)

					require.Equal(t, []pipeline.Run{
						ci,
						withDownstream(lint, withRule(deploy, pipeline.EndedLast)),
					}, built.Runs)
				})
			}
		})

		t.Run("other runs", func(t *testing.T) {
			t.Run("a run of an event that GitHub runs on the newest commit of the default branch is an other run, apart from the runs of the commit", func(t *testing.T) {
				for _, event := range []string{"issue_comment", "pull_request_review", "pull_request_review_comment", "schedule", "dynamic"} {
					t.Run(event, func(t *testing.T) {
						ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
						other := pipeline.Run{ID: 31, WorkflowName: "Triage", Event: event, Status: "completed", CreatedAt: pushed.Add(time.Hour), EndedAt: pushed.Add(time.Hour + time.Minute)}

						built := pipeline.New(commit, []pipeline.Run{other, ci}, nil)

						require.Equal(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}, OtherRuns: []pipeline.Run{other}}, built)
					})
				}
			})

			t.Run("a run of another event stays with the runs of the commit", func(t *testing.T) {
				for _, event := range []string{"push", "pull_request", "merge_group", "workflow_dispatch", "repository_dispatch", "workflow_run"} {
					t.Run(event, func(t *testing.T) {
						run := pipeline.Run{ID: 31, WorkflowName: "Triage", Event: event, Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(time.Minute)}

						built := pipeline.New(commit, []pipeline.Run{run}, nil)

						require.Equal(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}, built)
					})
				}
			})

			t.Run("the other runs come out in the order in which GitHub created them", func(t *testing.T) {
				nightly := pipeline.Run{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", CreatedAt: pushed.Add(time.Hour), EndedAt: pushed.Add(time.Hour + 9*time.Minute)}
				triage := pipeline.Run{ID: 31, WorkflowName: "Triage", Event: "issue_comment", Status: "completed", CreatedAt: pushed.Add(2 * time.Hour), EndedAt: pushed.Add(2*time.Hour + time.Minute)}
				review := pipeline.Run{ID: 35, WorkflowName: "Review", Event: "pull_request_review", Status: "completed", CreatedAt: pushed.Add(3 * time.Hour), EndedAt: pushed.Add(3*time.Hour + time.Minute)}

				built := pipeline.New(commit, []pipeline.Run{review, nightly, triage}, nil)

				require.Equal(t, []pipeline.Run{nightly, triage, review}, built.OtherRuns)
			})

			t.Run("a workflow_run run whose upstream run is an other run stays under it, in the other runs", func(t *testing.T) {
				ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
				nightly := pipeline.Run{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", CreatedAt: pushed.Add(time.Hour), EndedAt: pushed.Add(time.Hour + 9*time.Minute)}
				report := pipeline.Run{ID: 41, WorkflowName: "Report", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(time.Hour + 9*time.Minute), UpstreamWorkflows: []string{"Nightly"}}

				built := pipeline.New(commit, []pipeline.Run{report, nightly, ci}, nil)

				require.Equal(t, pipeline.Pipeline{
					Commit:    commit,
					Runs:      []pipeline.Run{ci},
					OtherRuns: []pipeline.Run{withDownstream(nightly, withRule(report, pipeline.EndedLast))},
				}, built)
			})

			t.Run("a commit whose only runs are other runs has no runs of the commit", func(t *testing.T) {
				triage := pipeline.Run{ID: 31, WorkflowName: "Triage", Event: "issue_comment", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(time.Minute)}

				built := pipeline.New(commit, []pipeline.Run{triage}, nil)

				require.Equal(t, pipeline.Pipeline{Commit: commit, OtherRuns: []pipeline.Run{triage}}, built)
			})
		})
	})
}

func withDownstream(run pipeline.Run, downstream ...pipeline.Run) pipeline.Run {
	run.Downstream = downstream
	return run
}

func withRule(run pipeline.Run, rule pipeline.Rule) pipeline.Run {
	run.Rule = rule
	return run
}
