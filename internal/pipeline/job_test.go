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
