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

	t.Run("waits for a concurrency group", func(t *testing.T) {
		t.Run("a job with the status pending waits for its concurrency group", func(t *testing.T) {
			require.True(t, pipeline.Job{Name: "deploy", Status: "pending", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "deploy-production"}}.WaitsForConcurrencyGroup())
		})

		t.Run("a job with another status does not wait for its concurrency group", func(t *testing.T) {
			for _, status := range []string{"queued", "requested", "waiting", "in_progress", "completed"} {
				t.Run(status, func(t *testing.T) {
					require.False(t, pipeline.Job{Name: "deploy", Status: status, ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "deploy-production"}}.WaitsForConcurrencyGroup())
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

	t.Run("failed before its first step", func(t *testing.T) {
		t.Run("a completed job of a failed conclusion that GitHub gave no step failed before its first step", func(t *testing.T) {
			for _, conclusion := range []string{"failure", "timed_out"} {
				t.Run(conclusion, func(t *testing.T) {
					job := pipeline.Job{Name: "test", Status: "completed", Conclusion: conclusion, StepCount: 0}

					require.True(t, job.FailedBeforeFirstStep())
				})
			}
		})

		t.Run("a failed job with steps, a cancelled job with no step, a job that succeeded with no step and a job that has not completed did not fail before their first step", func(t *testing.T) {
			for name, job := range map[string]pipeline.Job{
				"failed with steps":          {Name: "test", Status: "completed", Conclusion: "failure", FailedStep: pipeline.Step{Number: 5, Name: "Run unit and integration tests"}, StepCount: 7},
				"failed with no failed step": {Name: "test", Status: "completed", Conclusion: "timed_out", StepCount: 4},
				"cancelled with no step":     {Name: "test", Status: "completed", Conclusion: "cancelled", StepCount: 0},
				"success with no step":       {Name: "test", Status: "completed", Conclusion: "success", StepCount: 0},
				"in progress":                {Name: "test", Status: "in_progress", StepCount: 0},
				"queued":                     {Name: "test", Status: "queued", StepCount: 0},
			} {
				t.Run(name, func(t *testing.T) {
					require.False(t, job.FailedBeforeFirstStep())
				})
			}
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
