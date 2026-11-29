//go:build unit

package pipeline_test

import (
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	started := time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC)

	t.Run("run time", func(t *testing.T) {
		t.Run("a run that ended has the run time from its start to its end", func(t *testing.T) {
			run := pipeline.Run{Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}

			runTime, ok := run.RunTime(started.Add(time.Hour))

			require.True(t, ok)
			require.Equal(t, 6*time.Minute, runTime)
		})

		t.Run("a run in progress has the run time from its start to the time that the caller gives", func(t *testing.T) {
			run := pipeline.Run{Status: "in_progress", StartedAt: started}

			runTime, ok := run.RunTime(started.Add(95 * time.Second))

			require.True(t, ok)
			require.Equal(t, 95*time.Second, runTime)
		})

		t.Run("a run that waits for an approval after a job of it started has the run time from its start to the time that the caller gives", func(t *testing.T) {
			for _, startedJob := range []pipeline.Job{
				{Name: "staging", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{Name: "staging", Status: "in_progress", StartedAt: started},
			} {
				t.Run(startedJob.Status, func(t *testing.T) {
					run := pipeline.Run{Status: "waiting", StartedAt: started, Jobs: []pipeline.Job{
						{Name: "production", Status: "waiting", StartedAt: started.Add(time.Minute)},
						startedJob,
					}}

					runTime, ok := run.RunTime(started.Add(95 * time.Second))

					require.True(t, ok)
					require.Equal(t, 95*time.Second, runTime)
				})
			}
		})

		t.Run("a run whose jobs have not started has no run time, also when GitHub gives it a start time", func(t *testing.T) {
			for _, status := range []string{"queued", "waiting", "requested", "pending"} {
				t.Run(status, func(t *testing.T) {
					run := pipeline.Run{Status: status, StartedAt: started, Jobs: []pipeline.Job{{Name: "production", Status: status, StartedAt: started}}}

					_, ok := run.RunTime(started.Add(time.Minute))

					require.False(t, ok)
				})
			}
		})
	})

	t.Run("skipped", func(t *testing.T) {
		t.Run("a run with the conclusion skipped is skipped", func(t *testing.T) {
			run := pipeline.Run{Status: "completed", Conclusion: "skipped"}

			require.True(t, run.Skipped())
		})

		t.Run("a run with another conclusion, or with none yet, is not skipped", func(t *testing.T) {
			for _, conclusion := range []string{"success", "failure", "cancelled", ""} {
				t.Run(conclusion, func(t *testing.T) {
					run := pipeline.Run{Status: "completed", Conclusion: conclusion}

					require.False(t, run.Skipped())
				})
			}
		})
	})

	t.Run("manual", func(t *testing.T) {
		t.Run("a run with the event workflow_dispatch is a manual run", func(t *testing.T) {
			run := pipeline.Run{Event: "workflow_dispatch", Actor: "octocat", Status: "queued"}

			require.True(t, run.Manual())
		})

		t.Run("a run with another event is not a manual run", func(t *testing.T) {
			for _, event := range []string{"push", "workflow_run", "repository_dispatch", "schedule"} {
				t.Run(event, func(t *testing.T) {
					run := pipeline.Run{Event: event, Actor: "octocat", Status: "queued"}

					require.False(t, run.Manual())
				})
			}
		})
	})

	t.Run("started by another run", func(t *testing.T) {
		t.Run("a run with the event workflow_run was started by another run", func(t *testing.T) {
			run := pipeline.Run{Event: "workflow_run", Status: "queued"}

			require.True(t, run.StartedByAnotherRun())
		})

		t.Run("a run with another event was not started by another run", func(t *testing.T) {
			for _, event := range []string{"push", "workflow_dispatch", "repository_dispatch", "schedule"} {
				t.Run(event, func(t *testing.T) {
					run := pipeline.Run{Event: event, Status: "queued"}

					require.False(t, run.StartedByAnotherRun())
				})
			}
		})
	})

	t.Run("upstream run not found", func(t *testing.T) {
		t.Run("a workflow_run run with no rule has its upstream run not found", func(t *testing.T) {
			run := pipeline.Run{Event: "workflow_run", Status: "completed", Conclusion: "success"}

			require.True(t, run.UpstreamNotFound())
		})

		t.Run("a workflow_run run that a rule linked to its upstream run has its upstream run found", func(t *testing.T) {
			for _, rule := range []pipeline.Rule{pipeline.EndedLast, pipeline.EarlierAttempt} {
				t.Run(string(rule), func(t *testing.T) {
					run := pipeline.Run{Event: "workflow_run", Status: "completed", Conclusion: "success", Rule: rule}

					require.False(t, run.UpstreamNotFound())
				})
			}
		})

		t.Run("a run with another event has no upstream run to find", func(t *testing.T) {
			for _, event := range []string{"push", "pull_request", "workflow_dispatch", "schedule"} {
				t.Run(event, func(t *testing.T) {
					run := pipeline.Run{Event: event, Status: "completed", Conclusion: "success"}

					require.False(t, run.UpstreamNotFound())
				})
			}
		})
	})

	t.Run("wait after the upstream run", func(t *testing.T) {
		t.Run("a run that GitHub created after its upstream run ended has the wait from that end to its creation", func(t *testing.T) {
			ci := pipeline.Run{ID: 30433642, Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(6 * time.Minute)}
			deploy := pipeline.Run{ID: 30433650, Event: "workflow_run", Status: "queued", CreatedAt: started.Add(6*time.Minute + 4*time.Second)}

			wait, ok := deploy.UpstreamWaitTime(ci)

			require.True(t, ok)
			require.Equal(t, 4*time.Second, wait)
		})

		t.Run("a run that GitHub created at the end of its upstream run has a wait of 0", func(t *testing.T) {
			ci := pipeline.Run{ID: 30433642, Status: "completed", Conclusion: "failure", CreatedAt: started, StartedAt: started, EndedAt: started.Add(6 * time.Minute)}
			deploy := pipeline.Run{ID: 30433650, Event: "workflow_run", Status: "queued", CreatedAt: started.Add(6 * time.Minute)}

			wait, ok := deploy.UpstreamWaitTime(ci)

			require.True(t, ok)
			require.Equal(t, time.Duration(0), wait)
		})

		t.Run("a run has no wait after an upstream run that has not completed, also when GitHub gives the upstream run an end before the creation of the run", func(t *testing.T) {
			for _, status := range []string{"in_progress", "queued", "waiting"} {
				t.Run(status, func(t *testing.T) {
					ci := pipeline.Run{ID: 30433642, Status: status, CreatedAt: started, StartedAt: started, EndedAt: started.Add(time.Minute)}
					deploy := pipeline.Run{ID: 30433650, Event: "workflow_run", Status: "queued", CreatedAt: started.Add(6 * time.Minute)}

					_, ok := deploy.UpstreamWaitTime(ci)

					require.False(t, ok)
				})
			}
		})

		t.Run("a run has no wait after an upstream run that ended after GitHub created the run", func(t *testing.T) {
			ci := pipeline.Run{ID: 30433642, Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(6*time.Minute + time.Second)}
			deploy := pipeline.Run{ID: 30433650, Event: "workflow_run", Status: "queued", CreatedAt: started.Add(6 * time.Minute)}

			_, ok := deploy.UpstreamWaitTime(ci)

			require.False(t, ok)
		})

		t.Run("a run of the rule earlier attempt has no wait after the attempt of its upstream run that the pipeline holds, because that attempt ended after GitHub created the run", func(t *testing.T) {
			ci := pipeline.Run{ID: 30433642, WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 2, CreatedAt: started, StartedAt: started.Add(20 * time.Minute), EndedAt: started.Add(26 * time.Minute)}
			deploy := pipeline.Run{ID: 30433650, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, UpstreamWorkflows: []string{"CI"}, CreatedAt: started.Add(6 * time.Minute)}

			p := pipeline.New(pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"}, []pipeline.Run{ci, deploy}, nil)
			upstream := p.Runs[0]
			downstream := upstream.Downstream[0]
			_, ok := downstream.UpstreamWaitTime(upstream)

			require.Equal(t, pipeline.EarlierAttempt, downstream.Rule)
			require.False(t, ok)
		})
	})

	t.Run("job address", func(t *testing.T) {
		t.Run("a job of a run has the address of the run, /job/ and the ID of the job", func(t *testing.T) {
			run := pipeline.Run{ID: 30433701, Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701"}

			require.Equal(t, []string{
				"https://github.com/octo-org/payments/actions/runs/30433701/job/86201101",
				"https://github.com/octo-org/payments/actions/runs/30433701/job/86201102",
			}, []string{run.JobURL(pipeline.Job{ID: 86201101}), run.JobURL(pipeline.Job{ID: 86201102})})
		})

		t.Run("a job of a run at an attempt above 1 has the address of the run, /job/ and the ID of the job of that attempt", func(t *testing.T) {
			run := pipeline.Run{ID: 30433702, Attempt: 2, URL: "https://github.com/octo-org/payments/actions/runs/30433702"}

			require.Equal(t, "https://github.com/octo-org/payments/actions/runs/30433702/job/86201190", run.JobURL(pipeline.Job{ID: 86201190}))
		})

		t.Run("a job of a run on a GitHub Enterprise Server host has the address on that host", func(t *testing.T) {
			run := pipeline.Run{ID: 4120, Attempt: 1, URL: "https://github.example.com/octo-org/payments/actions/runs/4120"}

			require.Equal(t, "https://github.example.com/octo-org/payments/actions/runs/4120/job/9811", run.JobURL(pipeline.Job{ID: 9811}))
		})
	})

	t.Run("state", func(t *testing.T) {
		t.Run("a completed run takes its state from its conclusion, with neutral as skipped and every conclusion other than success, skipped, neutral and cancelled as failure", func(t *testing.T) {
			states := map[string]pipeline.State{
				"success":         pipeline.Success,
				"skipped":         pipeline.Skipped,
				"neutral":         pipeline.Skipped,
				"cancelled":       pipeline.Cancelled,
				"failure":         pipeline.Failure,
				"timed_out":       pipeline.Failure,
				"startup_failure": pipeline.Failure,
				"action_required": pipeline.Failure,
			}
			for conclusion, state := range states {
				t.Run(conclusion, func(t *testing.T) {
					run := pipeline.Run{Status: "completed", Conclusion: conclusion, StartedAt: started, EndedAt: started.Add(time.Minute)}

					require.Equal(t, state, run.State())
				})
			}
		})

		t.Run("a run in progress with no conclusion is in progress", func(t *testing.T) {
			run := pipeline.Run{Status: "in_progress", StartedAt: started}

			require.Equal(t, pipeline.InProgress, run.State())
		})

		t.Run("a run that waits for an approval after a job of it started is in progress", func(t *testing.T) {
			run := pipeline.Run{Status: "waiting", StartedAt: started, Jobs: []pipeline.Job{
				{Name: "staging", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{Name: "production", Status: "waiting"},
			}}

			require.Equal(t, pipeline.InProgress, run.State())
		})

		t.Run("a run whose jobs have not started is queued, also when GitHub gives it a start time", func(t *testing.T) {
			for _, status := range []string{"queued", "waiting", "requested", "pending"} {
				t.Run(status, func(t *testing.T) {
					run := pipeline.Run{Status: status, StartedAt: started, Jobs: []pipeline.Job{{Name: "production", Status: status, StartedAt: started}}}

					require.Equal(t, pipeline.Queued, run.State())
				})
			}
		})
	})
}
