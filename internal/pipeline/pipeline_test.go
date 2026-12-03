//go:build unit

package pipeline_test

import (
	"strings"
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

		t.Run("run name", func(t *testing.T) {
			t.Run("a workflow_run run goes under the run of the commit that its run name names, with the rule named in run name, also when the derived rule picks another candidate that ended later", func(t *testing.T) {
				ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute)}
				lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
				deploy := pipeline.Run{ID: 20, WorkflowName: "Deploy", RunName: "Deploy after run 12", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI", "Lint"}}

				built := pipeline.New(commit, []pipeline.Run{deploy, lint, ci}, nil)

				require.Equal(t, []pipeline.Run{
					withDownstream(ci, withRule(deploy, pipeline.NamedInRunName)),
					lint,
				}, built.Runs)
			})

			t.Run("the named run is the upstream run whatever its status, as while a re-run of it is in progress", func(t *testing.T) {
				ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "in_progress", Attempt: 2, CreatedAt: pushed}
				lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute)}
				deploy := pipeline.Run{ID: 20, WorkflowName: "Deploy", RunName: "Deploy after run 12", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI", "Lint"}}

				built := pipeline.New(commit, []pipeline.Run{deploy, lint, ci}, nil)

				require.Equal(t, []pipeline.Run{
					withDownstream(ci, withRule(deploy, pipeline.NamedInRunName)),
					lint,
				}, built.Runs)
			})

			upstreamWorkflows := []struct {
				name      string
				workflows []string
			}{
				{name: "its workflow is not an upstream workflow of the run", workflows: []string{"Lint"}},
				{name: "the run has no upstream workflows, because its workflow file is not at the commit", workflows: nil},
			}
			for _, upstream := range upstreamWorkflows {
				t.Run("the named run is the upstream run also when "+upstream.name, func(t *testing.T) {
					ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute)}
					lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
					deploy := pipeline.Run{ID: 20, WorkflowName: "Deploy", RunName: "Deploy after run 12", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: upstream.workflows}

					built := pipeline.New(commit, []pipeline.Run{deploy, lint, ci}, nil)

					require.Equal(t, []pipeline.Run{
						withDownstream(ci, withRule(deploy, pipeline.NamedInRunName)),
						lint,
					}, built.Runs)
				})
			}

			namingRun12 := []string{
				"after run 12 to staging",
				"Deploy (after run 12)",
				"Deploy after run 12x",
				"Deploy after run 12 after run 14",
			}
			for _, runName := range namingRun12 {
				t.Run("the run name "+runName+" names the run 12, from the lower-case text after run to the first character that is not a digit, the first such text counting", func(t *testing.T) {
					ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute)}
					lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
					deploy := pipeline.Run{ID: 20, WorkflowName: "Deploy", RunName: runName, Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI", "Lint"}}

					built := pipeline.New(commit, []pipeline.Run{deploy, lint, ci}, nil)

					require.Equal(t, []pipeline.Run{
						withDownstream(ci, withRule(deploy, pipeline.NamedInRunName)),
						lint,
					}, built.Runs)
				})
			}

			namingNoRun := []struct {
				name    string
				runName string
			}{
				{name: "a run name with no text after run", runName: "Deploy"},
				{name: "the text after run with no digits", runName: "Deploy after run x12"},
				{name: "the text after run at its end", runName: "Deploy after run"},
				{name: "the text after run in another case", runName: "Deploy After Run 12"},
				{name: "a run name that names a run that is not a run of the commit", runName: "Deploy after run 99"},
				{name: "a run name that names the run itself", runName: "Deploy after run 20"},
				{name: "a run name that names a run that GitHub created after the run", runName: "Deploy after run 30"},
			}
			for _, naming := range namingNoRun {
				t.Run(naming.name+" gives the upstream run of the derived rule", func(t *testing.T) {
					ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute)}
					lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
					deploy := pipeline.Run{ID: 20, WorkflowName: "Deploy", RunName: naming.runName, Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI", "Lint"}}
					docs := pipeline.Run{ID: 30, WorkflowName: "Docs", Event: "push", Status: "completed", CreatedAt: pushed.Add(7 * time.Minute), EndedAt: pushed.Add(8 * time.Minute)}

					built := pipeline.New(commit, []pipeline.Run{docs, deploy, lint, ci}, nil)

					require.Equal(t, []pipeline.Run{
						ci,
						withDownstream(lint, withRule(deploy, pipeline.EndedLast)),
						docs,
					}, built.Runs)
				})
			}

			t.Run("digits of the largest int64 name the run with that ID", func(t *testing.T) {
				ci := pipeline.Run{ID: 9223372036854775807, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute)}
				lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed.Add(time.Second), EndedAt: pushed.Add(6 * time.Minute)}
				deploy := pipeline.Run{ID: 20, WorkflowName: "Deploy", RunName: "Deploy after run 9223372036854775807", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI", "Lint"}}

				built := pipeline.New(commit, []pipeline.Run{deploy, lint, ci}, nil)

				require.Equal(t, []pipeline.Run{
					withDownstream(ci, withRule(deploy, pipeline.NamedInRunName)),
					lint,
				}, built.Runs)
			})

			t.Run("digits that do not fit an int64 name no run, not even the run with the largest ID", func(t *testing.T) {
				ci := pipeline.Run{ID: 9223372036854775807, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute)}
				lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Event: "push", Status: "completed", CreatedAt: pushed.Add(time.Second), EndedAt: pushed.Add(6 * time.Minute)}
				deploy := pipeline.Run{ID: 20, WorkflowName: "Deploy", RunName: "Deploy after run 9223372036854775808", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI", "Lint"}}

				built := pipeline.New(commit, []pipeline.Run{deploy, lint, ci}, nil)

				require.Equal(t, []pipeline.Run{
					ci,
					withDownstream(lint, withRule(deploy, pipeline.EndedLast)),
				}, built.Runs)
			})

			t.Run("a run name that names no run of the commit before the run gives the rule earlier attempt when the derived rule gives it", func(t *testing.T) {
				ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", Attempt: 2, CreatedAt: pushed, EndedAt: pushed.Add(40 * time.Minute)}
				deploy := pipeline.Run{ID: 20, WorkflowName: "Deploy", RunName: "Deploy after run 99", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI"}}

				built := pipeline.New(commit, []pipeline.Run{deploy, ci}, nil)

				require.Equal(t, []pipeline.Run{withDownstream(ci, withRule(deploy, pipeline.EarlierAttempt))}, built.Runs)
			})

			t.Run("a run name that names no run of the commit before the run gives no upstream run when the derived rule finds none", func(t *testing.T) {
				ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "in_progress", CreatedAt: pushed}
				deploy := pipeline.Run{ID: 20, WorkflowName: "Deploy", RunName: "Deploy after run 99", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI"}}

				built := pipeline.New(commit, []pipeline.Run{deploy, ci}, nil)

				require.Equal(t, []pipeline.Run{ci, deploy}, built.Runs)
			})

			t.Run("a run with another event gets no upstream run from its run name, as a workflow_dispatch run stays a manual run", func(t *testing.T) {
				ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute)}
				release := pipeline.Run{ID: 20, WorkflowName: "Release", RunName: "Release after run 12", Event: "workflow_dispatch", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute), UpstreamWorkflows: []string{"CI"}}

				built := pipeline.New(commit, []pipeline.Run{release, ci}, nil)

				require.Equal(t, []pipeline.Run{ci, release}, built.Runs)
			})

			t.Run("a run whose run name names an other run on the SHA stays under it, in the other runs", func(t *testing.T) {
				ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}
				nightly := pipeline.Run{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", CreatedAt: pushed.Add(time.Hour), EndedAt: pushed.Add(time.Hour + 9*time.Minute)}
				report := pipeline.Run{ID: 41, WorkflowName: "Report", RunName: "Report after run 40", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(time.Hour + 9*time.Minute), UpstreamWorkflows: []string{"CI"}}

				built := pipeline.New(commit, []pipeline.Run{report, nightly, ci}, nil)

				require.Equal(t, pipeline.Pipeline{
					Commit:    commit,
					Runs:      []pipeline.Run{ci},
					OtherRuns: []pipeline.Run{withDownstream(nightly, withRule(report, pipeline.NamedInRunName))},
				}, built)
			})
		})
	})

	t.Run("runs at every depth", func(t *testing.T) {
		t.Run("gives the runs of the pipeline and their downstream runs at every depth, in the order of their creation times, and not the other runs on the SHA", func(t *testing.T) {
			notify := pipeline.Run{ID: 19, WorkflowName: "Notify", Event: "workflow_run", CreatedAt: pushed.Add(13 * time.Minute)}
			deploy := withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", CreatedAt: pushed.Add(6 * time.Minute)}, notify)
			ci := withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", CreatedAt: pushed}, deploy)
			codeQL := pipeline.Run{ID: 16, WorkflowName: "CodeQL", Event: "push", CreatedAt: pushed.Add(time.Second)}
			nightly := pipeline.Run{ID: 40, WorkflowName: "Nightly", Event: "schedule", CreatedAt: pushed.Add(-time.Hour)}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, codeQL}, OtherRuns: []pipeline.Run{nightly}}

			require.Equal(t, []pipeline.Run{ci, codeQL, deploy, notify}, built.RunsAtEveryDepth())
		})

		t.Run("runs with the same creation time come in the order of their IDs", func(t *testing.T) {
			lint := pipeline.Run{ID: 102, WorkflowName: "Lint", Event: "workflow_run", CreatedAt: pushed.Add(time.Minute)}
			docs := pipeline.Run{ID: 101, WorkflowName: "Docs", Event: "push", CreatedAt: pushed.Add(time.Minute)}
			ci := withDownstream(pipeline.Run{ID: 100, WorkflowName: "CI", Event: "push", CreatedAt: pushed}, lint)
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, docs}}

			require.Equal(t, []pipeline.Run{ci, docs, lint}, built.RunsAtEveryDepth())
		})
	})

	t.Run("other runs at every depth", func(t *testing.T) {
		t.Run("gives the other runs on the SHA and their downstream runs at every depth, in the order of their creation times, and not the runs of the commit", func(t *testing.T) {
			label := pipeline.Run{ID: 45, WorkflowName: "Label", Event: "workflow_run", CreatedAt: pushed.Add(3 * time.Minute)}
			triage := withDownstream(pipeline.Run{ID: 41, WorkflowName: "Triage", Event: "issue_comment", CreatedAt: pushed.Add(time.Minute)}, label)
			nightly := pipeline.Run{ID: 43, WorkflowName: "Nightly", Event: "schedule", CreatedAt: pushed.Add(2 * time.Minute)}
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", CreatedAt: pushed}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}, OtherRuns: []pipeline.Run{triage, nightly}}

			require.Equal(t, []pipeline.Run{triage, nightly, label}, built.OtherRunsAtEveryDepth())
		})
	})

	t.Run("upstream of", func(t *testing.T) {
		t.Run("gives the run whose downstream runs hold the run, at every depth of the runs of the commit", func(t *testing.T) {
			notify := pipeline.Run{ID: 19, WorkflowName: "Notify", Event: "workflow_run", CreatedAt: pushed.Add(13 * time.Minute)}
			deploy := withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", CreatedAt: pushed.Add(6 * time.Minute)}, notify)
			ci := withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", CreatedAt: pushed}, deploy)
			codeQL := pipeline.Run{ID: 16, WorkflowName: "CodeQL", Event: "push", CreatedAt: pushed.Add(time.Second)}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{codeQL, ci}}

			upstreamOfDeploy, deployHasOne := built.UpstreamOf(deploy)
			upstreamOfNotify, notifyHasOne := built.UpstreamOf(notify)

			require.Equal(t, []any{ci, true, deploy, true}, []any{upstreamOfDeploy, deployHasOne, upstreamOfNotify, notifyHasOne})
		})

		t.Run("gives the upstream run of a run in the other runs on the SHA", func(t *testing.T) {
			report := pipeline.Run{ID: 41, WorkflowName: "Report", Event: "workflow_run", CreatedAt: pushed.Add(time.Hour + 9*time.Minute)}
			nightly := withDownstream(pipeline.Run{ID: 40, WorkflowName: "Nightly", Event: "schedule", CreatedAt: pushed.Add(time.Hour)}, report)
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", CreatedAt: pushed}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}, OtherRuns: []pipeline.Run{nightly}}

			upstream, found := built.UpstreamOf(report)

			require.True(t, found)
			require.Equal(t, nightly, upstream)
		})

		t.Run("a run at the top level of the runs of the commit or of the other runs on the SHA has no upstream run", func(t *testing.T) {
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", CreatedAt: pushed.Add(6 * time.Minute)}
			ci := withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", CreatedAt: pushed}, deploy)
			nightly := pipeline.Run{ID: 40, WorkflowName: "Nightly", Event: "schedule", CreatedAt: pushed.Add(time.Hour)}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}, OtherRuns: []pipeline.Run{nightly}}

			for _, run := range []pipeline.Run{ci, nightly} {
				upstream, found := built.UpstreamOf(run)

				require.False(t, found, run.WorkflowName)
				require.Equal(t, pipeline.Run{}, upstream, run.WorkflowName)
			}
		})
	})

	t.Run("state", func(t *testing.T) {
		t.Run("a pipeline whose runs are all queued is queued", func(t *testing.T) {
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
				{ID: 12, WorkflowName: "CI", Status: "queued", CreatedAt: pushed},
				{ID: 13, WorkflowName: "Lint", Status: "waiting", CreatedAt: pushed},
			}}

			state, ok := built.State()

			require.True(t, ok)
			require.Equal(t, pipeline.Queued, state)
		})

		t.Run("a pipeline in which a run started and a run has not completed is in progress", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"a run in progress": {Commit: commit, Runs: []pipeline.Run{
					{ID: 12, WorkflowName: "CI", Status: "in_progress", CreatedAt: pushed},
					{ID: 13, WorkflowName: "Lint", Status: "queued", CreatedAt: pushed},
				}},
				"a run in progress and a completed run that GitHub created after it": {Commit: commit, Runs: []pipeline.Run{
					{ID: 12, WorkflowName: "CI", Status: "in_progress", CreatedAt: pushed},
					{ID: 13, WorkflowName: "Lint", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Second)},
				}},
				"a completed run and a queued downstream run": {Commit: commit, Runs: []pipeline.Run{
					withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "failure", CreatedAt: pushed},
						pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute)}),
				}},
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					state, ok := built.State()

					require.True(t, ok)
					require.Equal(t, pipeline.InProgress, state)
				})
			}
		})

		t.Run("a pipeline whose runs have all completed takes the conclusion of failure, then cancelled with no success, then skipped when every run was skipped, then success", func(t *testing.T) {
			examples := []struct {
				conclusions []string
				state       pipeline.State
			}{
				{conclusions: []string{"success", "success"}, state: pipeline.Success},
				{conclusions: []string{"success", "failure"}, state: pipeline.Failure},
				{conclusions: []string{"cancelled", "timed_out"}, state: pipeline.Failure},
				{conclusions: []string{"skipped", "startup_failure"}, state: pipeline.Failure},
				{conclusions: []string{"cancelled", "skipped"}, state: pipeline.Cancelled},
				{conclusions: []string{"cancelled", "success"}, state: pipeline.Success},
				{conclusions: []string{"skipped", "neutral"}, state: pipeline.Skipped},
				{conclusions: []string{"skipped", "success"}, state: pipeline.Success},
			}
			for _, example := range examples {
				t.Run(strings.Join(example.conclusions, " and ")+" gives "+string(example.state), func(t *testing.T) {
					built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
						{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: example.conclusions[0], CreatedAt: pushed},
						{ID: 13, WorkflowName: "Lint", Status: "completed", Conclusion: example.conclusions[1], CreatedAt: pushed},
					}}

					state, ok := built.State()

					require.True(t, ok)
					require.Equal(t, example.state, state)
				})
			}
		})

		t.Run("a downstream run two levels down counts for the state", func(t *testing.T) {
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
				withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed},
					withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute)},
						pipeline.Run{ID: 19, WorkflowName: "Notify", Status: "completed", Conclusion: "failure", CreatedAt: pushed.Add(13 * time.Minute)})),
			}}

			state, ok := built.State()

			require.True(t, ok)
			require.Equal(t, pipeline.Failure, state)
		})

		t.Run("the other runs on the SHA do not count for the state", func(t *testing.T) {
			built := pipeline.Pipeline{
				Commit:    commit,
				Runs:      []pipeline.Run{{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed}},
				OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "in_progress", CreatedAt: pushed.Add(time.Hour)}},
			}

			state, ok := built.State()

			require.True(t, ok)
			require.Equal(t, pipeline.Success, state)
		})

		t.Run("a pipeline with no run has no state", func(t *testing.T) {
			built := pipeline.Pipeline{Commit: commit, OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "success", CreatedAt: pushed}}}

			_, ok := built.State()

			require.False(t, ok)
		})
	})

	t.Run("result", func(t *testing.T) {
		t.Run("a pipeline whose runs have all completed gives failure when a run failed, else cancelled when a run was cancelled, else skipped when every run was skipped or neutral, else success", func(t *testing.T) {
			examples := []struct {
				conclusions []string
				result      pipeline.State
			}{
				{conclusions: []string{"success", "success"}, result: pipeline.Success},
				{conclusions: []string{"success", "failure"}, result: pipeline.Failure},
				{conclusions: []string{"cancelled", "timed_out"}, result: pipeline.Failure},
				{conclusions: []string{"skipped", "startup_failure"}, result: pipeline.Failure},
				{conclusions: []string{"success", "action_required"}, result: pipeline.Failure},
				{conclusions: []string{"neutral", "stale"}, result: pipeline.Failure},
				{conclusions: []string{"failure", "cancelled"}, result: pipeline.Failure},
				{conclusions: []string{"cancelled", "skipped"}, result: pipeline.Cancelled},
				{conclusions: []string{"cancelled", "success"}, result: pipeline.Cancelled},
				{conclusions: []string{"skipped", "neutral"}, result: pipeline.Skipped},
				{conclusions: []string{"neutral", "neutral"}, result: pipeline.Skipped},
				{conclusions: []string{"skipped", "success"}, result: pipeline.Success},
				{conclusions: []string{"neutral", "success"}, result: pipeline.Success},
			}
			for _, example := range examples {
				t.Run(strings.Join(example.conclusions, " and ")+" gives "+string(example.result), func(t *testing.T) {
					built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
						{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: example.conclusions[0], CreatedAt: pushed},
						{ID: 13, WorkflowName: "Lint", Status: "completed", Conclusion: example.conclusions[1], CreatedAt: pushed},
					}}

					result, ok := built.Result()

					require.True(t, ok)
					require.Equal(t, example.result, result)
				})
			}
		})

		t.Run("a pipeline with a run at any depth that has not completed has no result", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"a queued run": {Commit: commit, Runs: []pipeline.Run{
					{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "failure", CreatedAt: pushed},
					{ID: 13, WorkflowName: "Lint", Status: "queued", CreatedAt: pushed},
				}},
				"a run in progress": {Commit: commit, Runs: []pipeline.Run{
					{ID: 12, WorkflowName: "CI", Status: "in_progress", CreatedAt: pushed},
					{ID: 13, WorkflowName: "Lint", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Second)},
				}},
				"a queued downstream run two levels down": {Commit: commit, Runs: []pipeline.Run{
					withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed},
						withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute)},
							pipeline.Run{ID: 19, WorkflowName: "Notify", Status: "queued", CreatedAt: pushed.Add(13 * time.Minute)})),
				}},
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					_, ok := built.Result()

					require.False(t, ok)
				})
			}
		})

		t.Run("a downstream run two levels down counts for the result", func(t *testing.T) {
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{
				withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed},
					withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute)},
						pipeline.Run{ID: 19, WorkflowName: "Notify", Status: "completed", Conclusion: "cancelled", CreatedAt: pushed.Add(13 * time.Minute)})),
			}}

			result, ok := built.Result()

			require.True(t, ok)
			require.Equal(t, pipeline.Cancelled, result)
		})

		t.Run("the other runs on the SHA do not count for the result", func(t *testing.T) {
			built := pipeline.Pipeline{
				Commit: commit,
				Runs:   []pipeline.Run{{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed}},
				OtherRuns: []pipeline.Run{
					{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "failure", CreatedAt: pushed.Add(time.Hour)},
					{ID: 41, WorkflowName: "Triage", Event: "issue_comment", Status: "in_progress", CreatedAt: pushed.Add(2 * time.Hour)},
				},
			}

			result, ok := built.Result()

			require.True(t, ok)
			require.Equal(t, pipeline.Success, result)
		})

		t.Run("a pipeline with no run has no result", func(t *testing.T) {
			built := pipeline.Pipeline{Commit: commit, OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "failure", CreatedAt: pushed}}}

			_, ok := built.Result()

			require.False(t, ok)
		})
	})

	t.Run("run count", func(t *testing.T) {
		t.Run("counts the runs of the pipeline at every depth, and not the other runs on the SHA", func(t *testing.T) {
			built := pipeline.Pipeline{
				Commit: commit,
				Runs: []pipeline.Run{
					withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", CreatedAt: pushed},
						withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", CreatedAt: pushed.Add(6 * time.Minute)},
							pipeline.Run{ID: 19, WorkflowName: "Notify", CreatedAt: pushed.Add(13 * time.Minute)})),
					{ID: 16, WorkflowName: "CodeQL", CreatedAt: pushed},
				},
				OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", CreatedAt: pushed.Add(time.Hour)}},
			}

			require.Equal(t, 4, built.RunCount())
		})
	})

	t.Run("job count", func(t *testing.T) {
		t.Run("counts the jobs of the runs of the pipeline at every depth, and not the jobs of the other runs on the SHA", func(t *testing.T) {
			built := pipeline.Pipeline{
				Commit: commit,
				Runs: []pipeline.Run{
					withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", CreatedAt: pushed, Jobs: []pipeline.Job{{ID: 1, Name: "build"}, {ID: 2, Name: "test"}}},
						pipeline.Run{ID: 13, WorkflowName: "Deploy", CreatedAt: pushed.Add(6 * time.Minute), Jobs: []pipeline.Job{{ID: 3, Name: "staging"}}}),
					{ID: 16, WorkflowName: "CodeQL", CreatedAt: pushed},
				},
				OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", CreatedAt: pushed.Add(time.Hour), Jobs: []pipeline.Job{{ID: 4, Name: "report"}}}},
			}

			require.Equal(t, 3, built.JobCount())
		})
	})

	t.Run("waits for a concurrency group", func(t *testing.T) {
		t.Run("a pipeline waits for a concurrency group while a run or a job of a run at any depth waits for its group", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"a run": {Commit: commit, Runs: []pipeline.Run{
					{ID: 12, Status: "completed", Conclusion: "success", CreatedAt: pushed},
					{ID: 16, Status: "pending", CreatedAt: pushed},
				}},
				"a downstream run": {Commit: commit, Runs: []pipeline.Run{
					withDownstream(pipeline.Run{ID: 12, Status: "completed", Conclusion: "success", CreatedAt: pushed}, pipeline.Run{ID: 13, Status: "pending", CreatedAt: pushed.Add(6 * time.Minute)}),
				}},
				"a job": {Commit: commit, Runs: []pipeline.Run{
					{ID: 12, Status: "in_progress", CreatedAt: pushed, Jobs: []pipeline.Job{{ID: 1, Name: "build", Status: "completed", Conclusion: "success"}, {ID: 2, Name: "deploy", Status: "pending"}}},
				}},
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					require.True(t, built.WaitsForConcurrencyGroup())
				})
			}
		})

		t.Run("a pipeline whose runs and jobs do not wait for their group does not wait, also when an other run on the SHA waits", func(t *testing.T) {
			built := pipeline.Pipeline{
				Commit: commit,
				Runs: []pipeline.Run{
					withDownstream(pipeline.Run{ID: 12, Status: "in_progress", CreatedAt: pushed, Jobs: []pipeline.Job{{ID: 1, Name: "build", Status: "queued"}}},
						pipeline.Run{ID: 13, Status: "queued", CreatedAt: pushed.Add(6 * time.Minute)}),
				},
				OtherRuns: []pipeline.Run{{ID: 40, Event: "schedule", Status: "pending", CreatedAt: pushed.Add(time.Hour), Jobs: []pipeline.Job{{ID: 4, Name: "report", Status: "pending"}}}},
			}

			require.False(t, built.WaitsForConcurrencyGroup())
		})
	})

	t.Run("end", func(t *testing.T) {
		t.Run("a pipeline whose runs have all completed ends at the latest end of a run or a job at every depth", func(t *testing.T) {
			lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(10 * time.Second), EndedAt: pushed.Add(2 * time.Minute)}
			notify := pipeline.Run{ID: 19, WorkflowName: "Notify", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(13 * time.Minute), EndedAt: pushed.Add(14 * time.Minute),
				Jobs: []pipeline.Job{
					{ID: 5, Name: "slack", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(14*time.Minute + 20*time.Second)},
					{ID: 6, Name: "email", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(13*time.Minute + 50*time.Second)},
				}}
			deploy := withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute), EndedAt: pushed.Add(13 * time.Minute)}, notify)
			ci := withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}, deploy)
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, lint}}

			end, ok := built.EndedAt()

			require.True(t, ok)
			require.Equal(t, pushed.Add(14*time.Minute+20*time.Second), end)
		})

		t.Run("a pipeline whose latest end is the end of a run with no jobs ends at that end", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute),
				Jobs: []pipeline.Job{{ID: 1, Name: "build", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(5 * time.Minute)}}}
			release := pipeline.Run{ID: 13, WorkflowName: "Release", Status: "completed", Conclusion: "startup_failure", CreatedAt: pushed.Add(time.Minute), EndedAt: pushed.Add(7 * time.Minute)}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{release, ci}}

			end, ok := built.EndedAt()

			require.True(t, ok)
			require.Equal(t, pushed.Add(7*time.Minute), end)
		})

		t.Run("a pipeline with a run at any depth that has not completed has no end", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"a run in progress that GitHub created first": {Commit: commit, Runs: []pipeline.Run{
					{ID: 12, WorkflowName: "CI", Status: "in_progress", CreatedAt: pushed},
					{ID: 13, WorkflowName: "Lint", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Second), EndedAt: pushed.Add(time.Minute)},
				}},
				"a queued downstream run two levels down": {Commit: commit, Runs: []pipeline.Run{
					withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)},
						withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute), EndedAt: pushed.Add(13 * time.Minute)},
							pipeline.Run{ID: 19, WorkflowName: "Notify", Status: "queued", CreatedAt: pushed.Add(13 * time.Minute)})),
				}},
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					_, ok := built.EndedAt()

					require.False(t, ok)
				})
			}
		})

		t.Run("the other runs on the SHA do not count for the end", func(t *testing.T) {
			built := pipeline.Pipeline{
				Commit: commit,
				Runs:   []pipeline.Run{{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}},
				OtherRuns: []pipeline.Run{
					{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Hour), EndedAt: pushed.Add(time.Hour + 9*time.Minute)},
					{ID: 41, WorkflowName: "Triage", Event: "issue_comment", Status: "in_progress", CreatedAt: pushed.Add(2 * time.Hour)},
				},
			}

			end, ok := built.EndedAt()

			require.True(t, ok)
			require.Equal(t, pushed.Add(6*time.Minute), end)
		})

		t.Run("a pipeline with no run has no end", func(t *testing.T) {
			built := pipeline.Pipeline{Commit: commit, OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(time.Minute)}}}

			_, ok := built.EndedAt()

			require.False(t, ok)
		})
	})

	t.Run("duration", func(t *testing.T) {
		now := pushed.Add(time.Hour)

		t.Run("a completed pipeline lasts from the earliest creation of a run to the latest end of a run or a job at every depth", func(t *testing.T) {
			lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(10 * time.Second), EndedAt: pushed.Add(2 * time.Minute)}
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute), EndedAt: pushed.Add(13 * time.Minute),
				Jobs: []pipeline.Job{
					{ID: 3, Name: "staging", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(10 * time.Minute)},
					{ID: 4, Name: "production", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(13*time.Minute + 30*time.Second)},
				}}
			ci := withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}, deploy)
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{lint, ci}}

			duration, ok := built.Duration(now)

			require.True(t, ok)
			require.Equal(t, 13*time.Minute+30*time.Second, duration)
		})

		t.Run("a completed pipeline whose last end is the end of a run with no jobs lasts to that end", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(5 * time.Minute),
				Jobs: []pipeline.Job{{ID: 1, Name: "build", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(5 * time.Minute)}}}
			release := pipeline.Run{ID: 13, WorkflowName: "Release", Status: "completed", Conclusion: "startup_failure", CreatedAt: pushed.Add(time.Minute), EndedAt: pushed.Add(7 * time.Minute)}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, release}}

			duration, ok := built.Duration(now)

			require.True(t, ok)
			require.Equal(t, 7*time.Minute, duration)
		})

		t.Run("a pipeline with a run that has not completed lasts from the earliest creation of a run to the time that the caller gives", func(t *testing.T) {
			ci := withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Minute), EndedAt: pushed.Add(6 * time.Minute)},
				pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "queued", CreatedAt: pushed.Add(6 * time.Minute)})
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}

			duration, ok := built.Duration(now)

			require.True(t, ok)
			require.Equal(t, 59*time.Minute, duration)
		})

		t.Run("the other runs on the SHA do not count for the duration", func(t *testing.T) {
			built := pipeline.Pipeline{
				Commit:    commit,
				Runs:      []pipeline.Run{{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}},
				OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "in_progress", CreatedAt: pushed.Add(-time.Hour)}},
			}

			duration, ok := built.Duration(now)

			require.True(t, ok)
			require.Equal(t, 6*time.Minute, duration)
		})

		t.Run("a pipeline with no run has no duration", func(t *testing.T) {
			built := pipeline.Pipeline{Commit: commit, OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(time.Minute)}}}

			_, ok := built.Duration(now)

			require.False(t, ok)
		})
	})

	t.Run("reached environments", func(t *testing.T) {
		t.Run("gives each environment and set of matrix values that a deploy job of a run at any depth deployed to with success, with the time from the creation of the first run to the end of the job, in the order of their times", func(t *testing.T) {
			lint := pipeline.Run{ID: 14, WorkflowName: "Lint", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(10 * time.Second), EndedAt: pushed.Add(2 * time.Minute)}
			release := pipeline.Run{ID: 15, WorkflowName: "Release", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(11 * time.Minute), EndedAt: pushed.Add(14 * time.Minute),
				Jobs: []pipeline.Job{{ID: 6, Name: "publish", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(13*time.Minute + 20*time.Second), Environment: "packages"}}}
			deploy := withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute), EndedAt: pushed.Add(11 * time.Minute),
				Jobs: []pipeline.Job{
					{ID: 2, Name: "build", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(7 * time.Minute)},
					{ID: 3, Name: "migrate", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(8 * time.Minute), Environment: "databases"},
					{ID: 4, Name: "Deploy api", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(10*time.Minute + 5*time.Second), Environment: "workers", MatrixValues: "api"},
					{ID: 5, Name: "Deploy invoices", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(9*time.Minute + 30*time.Second), Environment: "workers", MatrixValues: "invoices"},
				}}, release)
			ci := withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute)}, deploy)
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{lint, ci}}

			require.Equal(t, []pipeline.ReachedEnvironment{
				{Environment: pipeline.Environment{Name: "databases"}, TimeToReach: 8 * time.Minute},
				{Environment: pipeline.Environment{Name: "workers", MatrixValues: "invoices"}, TimeToReach: 9*time.Minute + 30*time.Second},
				{Environment: pipeline.Environment{Name: "workers", MatrixValues: "api"}, TimeToReach: 10*time.Minute + 5*time.Second},
				{Environment: pipeline.Environment{Name: "packages"}, TimeToReach: 13*time.Minute + 20*time.Second},
			}, built.ReachedEnvironments())
		})

		t.Run("deploy jobs whose environments differ only in case give one reached environment, with the time and the spelling of the deploy job that ended last", func(t *testing.T) {
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(9 * time.Minute),
				Jobs: []pipeline.Job{
					{ID: 3, Name: "production", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(5 * time.Minute), Environment: "Production"},
					{ID: 4, Name: "production again", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(7 * time.Minute), Environment: "production"},
					{ID: 5, Name: "production early", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(6 * time.Minute), Environment: "PRODUCTION"},
				}}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}

			require.Equal(t, []pipeline.ReachedEnvironment{
				{Environment: pipeline.Environment{Name: "production"}, TimeToReach: 7 * time.Minute},
			}, built.ReachedEnvironments())
		})

		t.Run("reached environments with the same time come in the order of their names with no regard to case, then of their matrix values", func(t *testing.T) {
			ended := pushed.Add(5 * time.Minute)
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: ended,
				Jobs: []pipeline.Job{
					{ID: 3, Name: "Deploy invoices", Status: "completed", Conclusion: "success", EndedAt: ended, Environment: "workers", MatrixValues: "invoices"},
					{ID: 4, Name: "staging", Status: "completed", Conclusion: "success", EndedAt: ended, Environment: "Staging"},
					{ID: 5, Name: "Deploy api", Status: "completed", Conclusion: "success", EndedAt: ended, Environment: "workers", MatrixValues: "api"},
					{ID: 6, Name: "canary", Status: "completed", Conclusion: "success", EndedAt: ended, Environment: "canary"},
				}}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}

			require.Equal(t, []pipeline.ReachedEnvironment{
				{Environment: pipeline.Environment{Name: "canary"}, TimeToReach: 5 * time.Minute},
				{Environment: pipeline.Environment{Name: "Staging"}, TimeToReach: 5 * time.Minute},
				{Environment: pipeline.Environment{Name: "workers", MatrixValues: "api"}, TimeToReach: 5 * time.Minute},
				{Environment: pipeline.Environment{Name: "workers", MatrixValues: "invoices"}, TimeToReach: 5 * time.Minute},
			}, built.ReachedEnvironments())
		})

		t.Run("a deploy job that failed, was cancelled, was skipped or has not ended gives no reached environment, and a job with no environment never counts", func(t *testing.T) {
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "in_progress", CreatedAt: pushed,
				Jobs: []pipeline.Job{
					{ID: 2, Name: "build", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(time.Minute)},
					{ID: 3, Name: "staging", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(4 * time.Minute), Environment: "staging"},
					{ID: 4, Name: "migrate", Status: "completed", Conclusion: "failure", EndedAt: pushed.Add(5 * time.Minute), Environment: "databases"},
					{ID: 5, Name: "canary", Status: "completed", Conclusion: "cancelled", EndedAt: pushed.Add(5 * time.Minute), Environment: "canary"},
					{ID: 6, Name: "preview", Status: "completed", Conclusion: "skipped", EndedAt: pushed.Add(5 * time.Minute), Environment: "preview"},
					{ID: 7, Name: "rehearsal", Status: "completed", Conclusion: "neutral", EndedAt: pushed.Add(5 * time.Minute), Environment: "rehearsal"},
					{ID: 8, Name: "Deploy api", Status: "in_progress", Environment: "workers", MatrixValues: "api"},
					{ID: 9, Name: "production", Status: "waiting", Environment: "production"},
				}}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}

			require.Equal(t, []pipeline.ReachedEnvironment{
				{Environment: pipeline.Environment{Name: "staging"}, TimeToReach: 4 * time.Minute},
			}, built.ReachedEnvironments())
		})

		t.Run("the deploy jobs of the other runs on the SHA do not count", func(t *testing.T) {
			built := pipeline.Pipeline{
				Commit: commit,
				Runs: []pipeline.Run{{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute),
					Jobs: []pipeline.Job{{ID: 3, Name: "staging", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(6 * time.Minute), Environment: "staging"}}}},
				OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(-time.Hour), EndedAt: pushed.Add(time.Minute),
					Jobs: []pipeline.Job{{ID: 9, Name: "production", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(time.Minute), Environment: "production"}}}},
			}

			require.Equal(t, []pipeline.ReachedEnvironment{
				{Environment: pipeline.Environment{Name: "staging"}, TimeToReach: 6 * time.Minute},
			}, built.ReachedEnvironments())
		})

		t.Run("a pipeline with no run gives no reached environment", func(t *testing.T) {
			built := pipeline.Pipeline{Commit: commit}

			require.Empty(t, built.ReachedEnvironments())
		})
	})

	t.Run("ended with only unsuccessful deploy jobs", func(t *testing.T) {
		t.Run("a pipeline whose runs all completed, with each deploy job failed, cancelled or skipped, ended with only unsuccessful deploy jobs", func(t *testing.T) {
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "failure", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute),
				Jobs: []pipeline.Job{
					{ID: 2, Name: "build", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(time.Minute)},
					{ID: 3, Name: "migrate", Status: "completed", Conclusion: "failure", EndedAt: pushed.Add(5 * time.Minute), Environment: "databases"},
					{ID: 4, Name: "canary", Status: "completed", Conclusion: "cancelled", EndedAt: pushed.Add(5 * time.Minute), Environment: "canary"},
					{ID: 5, Name: "production", Status: "completed", Conclusion: "skipped", EndedAt: pushed.Add(5 * time.Minute), Environment: "production"},
				}}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}

			require.True(t, built.EndedWithOnlyUnsuccessfulDeployJobs())
		})

		t.Run("the failed deploy job of a downstream run two levels down counts", func(t *testing.T) {
			notify := pipeline.Run{ID: 14, WorkflowName: "Notify", Status: "completed", Conclusion: "failure", CreatedAt: pushed.Add(9 * time.Minute), EndedAt: pushed.Add(10 * time.Minute),
				Jobs: []pipeline.Job{{ID: 4, Name: "production", Status: "completed", Conclusion: "failure", EndedAt: pushed.Add(10 * time.Minute), Environment: "production"}}}
			deploy := withDownstream(pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute), EndedAt: pushed.Add(9 * time.Minute)}, notify)
			ci := withDownstream(pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute),
				Jobs: []pipeline.Job{{ID: 2, Name: "build", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(6 * time.Minute)}}}, deploy)
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}}

			require.True(t, built.EndedWithOnlyUnsuccessfulDeployJobs())
		})

		t.Run("a pipeline with a run at any depth that has not completed gives false, also when each deploy job that GitHub listed failed or was skipped", func(t *testing.T) {
			preview := pipeline.Job{ID: 2, Name: "preview", Status: "completed", Conclusion: "skipped", EndedAt: pushed.Add(2 * time.Minute), Environment: "preview"}
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(2 * time.Minute), Jobs: []pipeline.Job{preview}}
			pipelines := map[string]pipeline.Pipeline{
				"a downstream run that GitHub queued with no job yet": {Commit: commit, Runs: []pipeline.Run{
					withDownstream(ci, pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(2*time.Minute + 3*time.Second)}),
				}},
				"a run in progress whose listed jobs all ended": {Commit: commit, Runs: []pipeline.Run{
					{ID: 13, WorkflowName: "Deploy", Status: "in_progress", CreatedAt: pushed, Jobs: []pipeline.Job{
						preview,
						{ID: 3, Name: "staging", Status: "completed", Conclusion: "failure", EndedAt: pushed.Add(5 * time.Minute), Environment: "staging"},
					}},
				}},
				"a run in progress with a deploy job that waits": {Commit: commit, Runs: []pipeline.Run{
					{ID: 13, WorkflowName: "Deploy", Status: "in_progress", CreatedAt: pushed, Jobs: []pipeline.Job{
						{ID: 3, Name: "staging", Status: "completed", Conclusion: "failure", EndedAt: pushed.Add(5 * time.Minute), Environment: "staging"},
						{ID: 4, Name: "production", Status: "waiting", Environment: "production"},
					}},
				}},
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					require.False(t, built.EndedWithOnlyUnsuccessfulDeployJobs())
				})
			}
		})

		t.Run("a completed run with a deploy job that GitHub still gives as not ended gives false, also when its other deploy jobs failed", func(t *testing.T) {
			for _, status := range []string{"queued", "waiting", "in_progress"} {
				t.Run(status, func(t *testing.T) {
					deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute),
						Jobs: []pipeline.Job{
							{ID: 3, Name: "staging", Status: "completed", Conclusion: "failure", EndedAt: pushed.Add(5 * time.Minute), Environment: "staging"},
							{ID: 4, Name: "production", Status: status, Environment: "production"},
						}}
					built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}

					require.False(t, built.EndedWithOnlyUnsuccessfulDeployJobs())
				})
			}
		})

		t.Run("a pipeline with a deploy job that ended with success gives false", func(t *testing.T) {
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Status: "completed", Conclusion: "failure", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute),
				Jobs: []pipeline.Job{
					{ID: 3, Name: "staging", Status: "completed", Conclusion: "success", EndedAt: pushed.Add(4 * time.Minute), Environment: "staging"},
					{ID: 4, Name: "production", Status: "completed", Conclusion: "failure", EndedAt: pushed.Add(6 * time.Minute), Environment: "production"},
				}}
			built := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}}

			require.False(t, built.EndedWithOnlyUnsuccessfulDeployJobs())
		})

		t.Run("a pipeline with no deploy job gives false, also when a deploy job of an other run on the SHA failed", func(t *testing.T) {
			built := pipeline.Pipeline{
				Commit: commit,
				Runs: []pipeline.Run{{ID: 12, WorkflowName: "CI", Event: "pull_request", Status: "completed", Conclusion: "failure", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute),
					Jobs: []pipeline.Job{{ID: 2, Name: "build", Status: "completed", Conclusion: "failure", EndedAt: pushed.Add(6 * time.Minute)}}}},
				OtherRuns: []pipeline.Run{{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "failure", CreatedAt: pushed, EndedAt: pushed.Add(time.Minute),
					Jobs: []pipeline.Job{{ID: 9, Name: "production", Status: "completed", Conclusion: "failure", EndedAt: pushed.Add(time.Minute), Environment: "production"}}}},
			}

			require.False(t, built.EndedWithOnlyUnsuccessfulDeployJobs())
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
