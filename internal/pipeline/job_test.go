//go:build unit

package pipeline_test

import (
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestJob(t *testing.T) {
	started := time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC)

	t.Run("run time", func(t *testing.T) {
		t.Run("a job that ended has the run time from its start to its end", func(t *testing.T) {
			job := pipeline.Job{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(169 * time.Second)}

			runTime, ok := job.RunTime(started.Add(time.Hour))

			require.True(t, ok)
			require.Equal(t, 169*time.Second, runTime)
		})

		t.Run("a job in progress has the run time from its start to the time that the caller gives", func(t *testing.T) {
			job := pipeline.Job{Name: "test", Status: "in_progress", StartedAt: started}

			runTime, ok := job.RunTime(started.Add(43 * time.Second))

			require.True(t, ok)
			require.Equal(t, 43*time.Second, runTime)
		})

		t.Run("a job that has not started has no run time, also when GitHub gives it a start time", func(t *testing.T) {
			for _, status := range []string{"queued", "waiting", "requested", "pending"} {
				t.Run(status, func(t *testing.T) {
					job := pipeline.Job{Name: "production", Status: status, StartedAt: started}

					_, ok := job.RunTime(started.Add(time.Minute))

					require.False(t, ok)
				})
			}
		})
	})

	t.Run("wait", func(t *testing.T) {
		created := started.Add(-7 * time.Second)

		t.Run("a job in progress or completed waits from its creation to its start", func(t *testing.T) {
			jobs := []pipeline.Job{
				{Name: "test", Status: "in_progress", CreatedAt: created, StartedAt: started},
				{Name: "build", Status: "completed", Conclusion: "success", CreatedAt: created, StartedAt: started, EndedAt: started.Add(169 * time.Second)},
			}
			for _, job := range jobs {
				t.Run(job.Status, func(t *testing.T) {
					wait, ok := job.WaitTime(started.Add(time.Hour))

					require.True(t, ok)
					require.Equal(t, 7*time.Second, wait)
				})
			}
		})

		t.Run("a job that has not started waits from its creation to the time that the caller gives, also when GitHub gives it a start time", func(t *testing.T) {
			for _, status := range []string{"queued", "waiting", "requested", "pending"} {
				t.Run(status, func(t *testing.T) {
					job := pipeline.Job{Name: "production", Status: status, CreatedAt: created, StartedAt: created}

					wait, ok := job.WaitTime(created.Add(95 * time.Second))

					require.True(t, ok)
					require.Equal(t, 95*time.Second, wait)
				})
			}
		})

		t.Run("a skipped job has no wait", func(t *testing.T) {
			job := pipeline.Job{Name: "production", Status: "completed", Conclusion: "skipped", CreatedAt: created, StartedAt: started, EndedAt: started}

			_, ok := job.WaitTime(started.Add(time.Hour))

			require.False(t, ok)
		})

		t.Run("a job that GitHub gives no creation time has no wait", func(t *testing.T) {
			job := pipeline.Job{Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(169 * time.Second)}

			_, ok := job.WaitTime(started.Add(time.Hour))

			require.False(t, ok)
		})

		t.Run("a job that started at its creation waits 0s", func(t *testing.T) {
			job := pipeline.Job{Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(time.Minute)}

			wait, ok := job.WaitTime(started.Add(time.Hour))

			require.True(t, ok)
			require.Equal(t, time.Duration(0), wait)
		})

		t.Run("a job whose start is before its creation has no wait", func(t *testing.T) {
			job := pipeline.Job{Name: "build", Status: "completed", Conclusion: "failure", CreatedAt: started, StartedAt: created, EndedAt: started.Add(time.Minute)}

			_, ok := job.WaitTime(started.Add(time.Hour))

			require.False(t, ok)
		})
	})

	t.Run("skipped", func(t *testing.T) {
		t.Run("a job with the conclusion skipped is skipped", func(t *testing.T) {
			job := pipeline.Job{Name: "production", Status: "completed", Conclusion: "skipped"}

			require.True(t, job.Skipped())
		})

		t.Run("a job with another conclusion, or with none yet, is not skipped", func(t *testing.T) {
			for _, conclusion := range []string{"success", "failure", "cancelled", ""} {
				t.Run(conclusion, func(t *testing.T) {
					job := pipeline.Job{Name: "production", Status: "completed", Conclusion: conclusion}

					require.False(t, job.Skipped())
				})
			}
		})
	})

	t.Run("waits for approval", func(t *testing.T) {
		t.Run("a job with the status waiting waits for approval", func(t *testing.T) {
			require.True(t, pipeline.Job{Name: "deploy", Status: "waiting", Environment: "production"}.WaitsForApproval())
		})

		t.Run("a job with another status does not wait for approval", func(t *testing.T) {
			for _, status := range []string{"queued", "in_progress", "completed", "pending", "requested"} {
				t.Run(status, func(t *testing.T) {
					require.False(t, pipeline.Job{Name: "deploy", Status: status, Environment: "production"}.WaitsForApproval())
				})
			}
		})
	})

	t.Run("ended with no approval", func(t *testing.T) {
		created := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
		ended := created.Add(41 * time.Minute)

		t.Run("a completed job that did not start after its creation, whose approval has a rejected review or no review, ended with no approval", func(t *testing.T) {
			approvals := map[string]pipeline.Approval{
				"rejected review": {Environment: "production", Review: &pipeline.Review{ReviewedBy: "octocat", ReviewedAt: ended}},
				"no review":       {Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}},
			}
			for name, approval := range approvals {
				t.Run(name, func(t *testing.T) {
					job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: ended, Environment: "production"}

					require.True(t, job.EndedWithNoApproval(approval))
				})
			}
		})

		t.Run("a completed job whose approval has an approving review did not end with no approval", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: ended, Environment: "production"}
			approval := pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: created.Add(time.Minute)}}

			require.False(t, job.EndedWithNoApproval(approval))
		})

		t.Run("a job that has not completed did not end with no approval", func(t *testing.T) {
			approval := pipeline.Approval{Environment: "production"}
			for _, status := range []string{"waiting", "queued", "in_progress"} {
				t.Run(status, func(t *testing.T) {
					job := pipeline.Job{Name: "deploy", Status: status, CreatedAt: created, StartedAt: created, Environment: "production"}

					require.False(t, job.EndedWithNoApproval(approval))
				})
			}
		})

		t.Run("a completed job that started after its creation did not end with no approval", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "failure", CreatedAt: created, StartedAt: created.Add(time.Second), EndedAt: ended, Environment: "production"}

			require.False(t, job.EndedWithNoApproval(pipeline.Approval{Environment: "production"}))
		})

		t.Run("a skipped job, and a job with no creation time, did not end with no approval", func(t *testing.T) {
			jobs := map[string]pipeline.Job{
				"skipped":          {Name: "deploy", Status: "completed", Conclusion: "skipped", CreatedAt: created, StartedAt: created, EndedAt: created, Environment: "production"},
				"no creation time": {Name: "deploy", Status: "completed", Conclusion: "cancelled", EndedAt: ended, Environment: "production"},
			}
			for name, job := range jobs {
				t.Run(name, func(t *testing.T) {
					require.False(t, job.EndedWithNoApproval(pipeline.Approval{Environment: "production"}))
				})
			}
		})
	})

	t.Run("wait for approval", func(t *testing.T) {
		created := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
		reviewed := created.Add(382 * time.Second)
		start := reviewed.Add(3 * time.Second)
		end := start.Add(169 * time.Second)
		now := end.Add(time.Hour)
		approved := pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: reviewed}}

		t.Run("a job that waits for approval waits from its creation to the time that the caller gives, also when its approval has an approving review", func(t *testing.T) {
			approvals := map[string]pipeline.Approval{
				"no review":        {Environment: "production"},
				"approving review": approved,
			}
			for name, approval := range approvals {
				t.Run(name, func(t *testing.T) {
					job := pipeline.Job{Name: "deploy", Status: "waiting", CreatedAt: created, StartedAt: created, Environment: "production"}

					wait, ok := job.ApprovalWaitTime(approval, created.Add(95*time.Second))

					require.True(t, ok)
					require.Equal(t, 95*time.Second, wait)
				})
			}
		})

		t.Run("a job that waits for approval, at the time of its creation, waited 0s for approval", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "waiting", CreatedAt: created, StartedAt: created, Environment: "production"}

			wait, ok := job.ApprovalWaitTime(pipeline.Approval{Environment: "production"}, created)

			require.True(t, ok)
			require.Equal(t, time.Duration(0), wait)
		})

		t.Run("a job with an approving review waits for approval from its creation to the time of the review", func(t *testing.T) {
			jobs := []pipeline.Job{
				{Name: "deploy", Status: "queued", CreatedAt: created, StartedAt: created, Environment: "production"},
				{Name: "deploy", Status: "in_progress", CreatedAt: created, StartedAt: start, Environment: "production"},
				{Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: created, StartedAt: start, EndedAt: end, Environment: "production"},
			}
			for _, job := range jobs {
				t.Run(job.Status, func(t *testing.T) {
					wait, ok := job.ApprovalWaitTime(approved, now)

					require.True(t, ok)
					require.Equal(t, 382*time.Second, wait)
				})
			}
		})

		t.Run("a job that ended with no approval waits for approval from its creation to its end", func(t *testing.T) {
			approvals := map[string]pipeline.Approval{
				"rejected review": {Environment: "production", Review: &pipeline.Review{ReviewedBy: "octocat", ReviewedAt: reviewed}},
				"no review":       {Environment: "production"},
			}
			for name, approval := range approvals {
				t.Run(name, func(t *testing.T) {
					job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: end, Environment: "production"}

					wait, ok := job.ApprovalWaitTime(approval, now)

					require.True(t, ok)
					require.Equal(t, end.Sub(created), wait)
				})
			}
		})

		t.Run("the wait for approval never goes past the start of a job that started after its creation", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: created, StartedAt: reviewed.Add(-2 * time.Second), EndedAt: end, Environment: "production"}

			wait, ok := job.ApprovalWaitTime(approved, now)

			require.True(t, ok)
			require.Equal(t, 380*time.Second, wait)
		})

		t.Run("a job gives no wait for approval when its approval gives no end of the wait", func(t *testing.T) {
			jobs := map[string]struct {
				job      pipeline.Job
				approval pipeline.Approval
				now      time.Time
			}{
				"an approving review with no time": {
					job:      pipeline.Job{Name: "deploy", Status: "in_progress", CreatedAt: created, StartedAt: start, Environment: "production"},
					approval: pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat"}},
					now:      now,
				},
				"a review before the creation of the job": {
					job:      pipeline.Job{Name: "deploy", Status: "in_progress", CreatedAt: created, StartedAt: start, Environment: "production"},
					approval: pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: created.Add(-time.Second)}},
					now:      now,
				},
				"a job that is queued with no review": {
					job:      pipeline.Job{Name: "deploy", Status: "queued", CreatedAt: created, StartedAt: created, Environment: "production"},
					approval: pipeline.Approval{Environment: "production"},
					now:      now,
				},
				"a job in progress with a rejected review": {
					job:      pipeline.Job{Name: "deploy", Status: "in_progress", CreatedAt: created, StartedAt: start, Environment: "production"},
					approval: pipeline.Approval{Environment: "production", Review: &pipeline.Review{ReviewedBy: "octocat", ReviewedAt: reviewed}},
					now:      now,
				},
				"a job that started at its creation with an approving review": {
					job:      pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: end, Environment: "production"},
					approval: approved,
					now:      now,
				},
				"a skipped job": {
					job:      pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "skipped", CreatedAt: created, StartedAt: start, EndedAt: start, Environment: "production"},
					approval: approved,
					now:      now,
				},
				"a job with no creation time": {
					job:      pipeline.Job{Name: "deploy", Status: "waiting", Environment: "production"},
					approval: pipeline.Approval{Environment: "production"},
					now:      now,
				},
				"a job that waits, at a time before its creation": {
					job:      pipeline.Job{Name: "deploy", Status: "waiting", CreatedAt: created, StartedAt: created, Environment: "production"},
					approval: pipeline.Approval{Environment: "production"},
					now:      created.Add(-time.Second),
				},
			}
			for name, given := range jobs {
				t.Run(name, func(t *testing.T) {
					wait, ok := given.job.ApprovalWaitTime(given.approval, given.now)

					require.False(t, ok)
					require.Zero(t, wait)
				})
			}
		})
	})

	t.Run("wait for a runner", func(t *testing.T) {
		created := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
		reviewed := created.Add(382 * time.Second)
		start := reviewed.Add(3 * time.Second)
		end := start.Add(169 * time.Second)
		approved := pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: reviewed}}

		t.Run("a job with an approving review waits for a runner from the review to its start", func(t *testing.T) {
			jobs := []pipeline.Job{
				{Name: "deploy", Status: "in_progress", CreatedAt: created, StartedAt: start, Environment: "production"},
				{Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: created, StartedAt: start, EndedAt: end, Environment: "production"},
			}
			for _, job := range jobs {
				t.Run(job.Status, func(t *testing.T) {
					runnerWait, ok := job.RunnerWaitTime(approved, end.Add(time.Hour))

					require.True(t, ok)
					require.Equal(t, 3*time.Second, runnerWait)
				})
			}
		})

		t.Run("a queued job with an approving review waits for a runner from the review to the time that the caller gives", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "queued", CreatedAt: created, StartedAt: created, Environment: "production"}

			runnerWait, ok := job.RunnerWaitTime(approved, reviewed.Add(11*time.Second))

			require.True(t, ok)
			require.Equal(t, 11*time.Second, runnerWait)
		})

		t.Run("a job that waits for approval, and a job that ended with no approval, have no wait for a runner", func(t *testing.T) {
			jobs := map[string]pipeline.Job{
				"waits for approval":                     {Name: "deploy", Status: "waiting", CreatedAt: created, StartedAt: created, Environment: "production"},
				"ended with no approval":                 {Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: end, Environment: "production"},
				"ended with no approval at its creation": {Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: created, Environment: "production"},
			}
			for name, job := range jobs {
				t.Run(name, func(t *testing.T) {
					wait, ok := job.RunnerWaitTime(pipeline.Approval{Environment: "production"}, end.Add(time.Hour))

					require.False(t, ok)
					require.Zero(t, wait)
				})
			}
		})

		t.Run("a skipped job, and a job with no creation time, have no wait for a runner", func(t *testing.T) {
			jobs := map[string]pipeline.Job{
				"skipped":          {Name: "deploy", Status: "completed", Conclusion: "skipped", CreatedAt: created, StartedAt: start, EndedAt: start, Environment: "production"},
				"no creation time": {Name: "deploy", Status: "in_progress", StartedAt: start, Environment: "production"},
			}
			for name, job := range jobs {
				t.Run(name, func(t *testing.T) {
					_, ok := job.RunnerWaitTime(pipeline.Approval{Environment: "production"}, end.Add(time.Hour))

					require.False(t, ok)
				})
			}
		})

		t.Run("a job that started at the time of its review waited 0s for a runner", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "in_progress", CreatedAt: created, StartedAt: reviewed, Environment: "production"}

			runnerWait, ok := job.RunnerWaitTime(approved, end)

			require.True(t, ok)
			require.Equal(t, time.Duration(0), runnerWait)
		})

		t.Run("a job with no wait for approval waits for a runner from its creation, as its wait does", func(t *testing.T) {
			jobs := map[string]struct {
				job      pipeline.Job
				approval pipeline.Approval
				wait     time.Duration
			}{
				"a queued job whose approval has no review": {
					job:      pipeline.Job{Name: "deploy", Status: "queued", CreatedAt: created, StartedAt: created, Environment: "production"},
					approval: pipeline.Approval{Environment: "production"},
					wait:     445 * time.Second,
				},
				"a job whose approving review has no time": {
					job:      pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: created, StartedAt: start, EndedAt: end, Environment: "production"},
					approval: pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat"}},
					wait:     385 * time.Second,
				},
			}
			for name, given := range jobs {
				t.Run(name, func(t *testing.T) {
					runnerWait, ok := given.job.RunnerWaitTime(given.approval, start.Add(time.Minute))

					require.True(t, ok)
					require.Equal(t, given.wait, runnerWait)
				})
			}
		})

		t.Run("a queued job whose review is after the time that the caller gives has no wait for a runner", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "queued", CreatedAt: created, StartedAt: created, Environment: "production"}

			runnerWait, ok := job.RunnerWaitTime(approved, reviewed.Add(-time.Second))

			require.False(t, ok)
			require.Zero(t, runnerWait)
		})
	})

	t.Run("environment with matrix values", func(t *testing.T) {
		t.Run("a deploy job of a matrix gives its environment with its matrix values, named with the matrix values after a dot", func(t *testing.T) {
			job := pipeline.Job{Name: "Deploy invoices, eu", Environment: "workers", MatrixValues: "invoices, eu"}

			environment, deployJob := job.EnvironmentWithMatrixValues()

			require.True(t, deployJob)
			require.Equal(t, pipeline.Environment{Name: "workers", MatrixValues: "invoices, eu"}, environment)
			require.Equal(t, "workers · invoices, eu", environment.NameWithMatrixValues())
		})

		t.Run("a deploy job with no matrix values gives its environment alone", func(t *testing.T) {
			job := pipeline.Job{Name: "production", Environment: "Production"}

			environment, deployJob := job.EnvironmentWithMatrixValues()

			require.True(t, deployJob)
			require.Equal(t, "Production", environment.NameWithMatrixValues())
		})

		t.Run("a job with no environment is not a deploy job, also when it has matrix values", func(t *testing.T) {
			job := pipeline.Job{Name: "test (1.27)", MatrixValues: "1.27"}

			_, deployJob := job.EnvironmentWithMatrixValues()

			require.False(t, deployJob)
		})
	})

	t.Run("reached environment", func(t *testing.T) {
		t.Run("a deploy job that ended with success reached its environment with its matrix values", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy (invoices)", Status: "completed", Conclusion: "success", Environment: "workers", MatrixValues: "invoices"}

			environment, reached := job.Reached()

			require.True(t, reached)
			require.Equal(t, pipeline.Environment{Name: "workers", MatrixValues: "invoices"}, environment)
		})

		t.Run("a deploy job that failed, was cancelled, was skipped or has not ended reached no environment", func(t *testing.T) {
			for _, job := range []pipeline.Job{
				{Name: "production", Status: "completed", Conclusion: "failure", Environment: "production"},
				{Name: "production", Status: "completed", Conclusion: "cancelled", Environment: "production"},
				{Name: "production", Status: "completed", Conclusion: "skipped", Environment: "production"},
				{Name: "production", Status: "in_progress", Environment: "production"},
				{Name: "production", Status: "queued", Environment: "production"},
			} {
				t.Run(job.Status+" "+job.Conclusion, func(t *testing.T) {
					_, reached := job.Reached()

					require.False(t, reached)
				})
			}
		})

		t.Run("a job with no environment that ended with success reached no environment", func(t *testing.T) {
			job := pipeline.Job{Name: "build", Status: "completed", Conclusion: "success"}

			_, reached := job.Reached()

			require.False(t, reached)
		})
	})

	t.Run("state", func(t *testing.T) {
		t.Run("a completed job takes its state from its conclusion, with neutral as skipped and every conclusion other than success, skipped, neutral and cancelled as failure", func(t *testing.T) {
			states := map[string]pipeline.State{
				"success":   pipeline.Success,
				"skipped":   pipeline.Skipped,
				"neutral":   pipeline.Skipped,
				"cancelled": pipeline.Cancelled,
				"failure":   pipeline.Failure,
				"timed_out": pipeline.Failure,
			}
			for conclusion, state := range states {
				t.Run(conclusion, func(t *testing.T) {
					job := pipeline.Job{Name: "build", Status: "completed", Conclusion: conclusion, StartedAt: started, EndedAt: started.Add(time.Minute)}

					require.Equal(t, state, job.State())
				})
			}
		})

		t.Run("a job in progress is in progress", func(t *testing.T) {
			job := pipeline.Job{Name: "test", Status: "in_progress", StartedAt: started}

			require.Equal(t, pipeline.InProgress, job.State())
		})

		t.Run("a job that has not started is queued, also when GitHub gives it a start time", func(t *testing.T) {
			for _, status := range []string{"queued", "waiting", "requested", "pending"} {
				t.Run(status, func(t *testing.T) {
					job := pipeline.Job{Name: "production", Status: status, StartedAt: started}

					require.Equal(t, pipeline.Queued, job.State())
				})
			}
		})
	})
}
