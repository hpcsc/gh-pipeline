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
}
