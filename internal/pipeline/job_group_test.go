//go:build unit

package pipeline_test

import (
	"strings"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestJobGroup(t *testing.T) {
	at := func(minute, second int) time.Time { return time.Date(2026, 11, 20, 9, minute, second, 0, time.UTC) }

	t.Run("state", func(t *testing.T) {
		t.Run("a group whose jobs are all queued is queued", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "test (1.26)", Status: "queued"},
				{Name: "test (1.27)", Status: "waiting"},
			}}

			require.Equal(t, pipeline.Queued, group.State())
		})

		t.Run("a group with a job that has not completed and a job that started or completed is in progress", func(t *testing.T) {
			groups := map[string]pipeline.JobGroup{
				"a job in progress and a queued job": {Jobs: []pipeline.Job{
					{Name: "test (1.26)", Status: "queued"},
					{Name: "test (1.27)", Status: "in_progress", StartedAt: at(14, 20)},
				}},
				"a completed job and a queued job": {Jobs: []pipeline.Job{
					{Name: "test (1.26)", Status: "completed", Conclusion: "failure", StartedAt: at(14, 20), EndedAt: at(15, 30)},
					{Name: "test (1.27)", Status: "queued"},
				}},
				"a job in progress and a completed job": {Jobs: []pipeline.Job{
					{Name: "test (1.26)", Status: "in_progress", StartedAt: at(14, 25)},
					{Name: "test (1.27)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 30)},
				}},
			}
			for name, group := range groups {
				t.Run(name, func(t *testing.T) {
					require.Equal(t, pipeline.InProgress, group.State())
				})
			}
		})

		t.Run("a group whose jobs all completed is failure when a job failed, else cancelled when a job was cancelled, else skipped when every job was skipped or neutral, else success", func(t *testing.T) {
			examples := []struct {
				conclusions []string
				state       pipeline.State
			}{
				{conclusions: []string{"success", "success"}, state: pipeline.Success},
				{conclusions: []string{"success", "failure"}, state: pipeline.Failure},
				{conclusions: []string{"cancelled", "timed_out"}, state: pipeline.Failure},
				{conclusions: []string{"failure", "cancelled"}, state: pipeline.Failure},
				{conclusions: []string{"cancelled", "skipped"}, state: pipeline.Cancelled},
				{conclusions: []string{"success", "cancelled"}, state: pipeline.Cancelled},
				{conclusions: []string{"skipped", "neutral"}, state: pipeline.Skipped},
				{conclusions: []string{"neutral", "neutral"}, state: pipeline.Skipped},
				{conclusions: []string{"skipped", "success"}, state: pipeline.Success},
			}
			for _, example := range examples {
				t.Run(strings.Join(example.conclusions, " and ")+" gives "+string(example.state), func(t *testing.T) {
					group := pipeline.JobGroup{Jobs: []pipeline.Job{
						{Name: "test (1.26)", Status: "completed", Conclusion: example.conclusions[0], StartedAt: at(14, 20), EndedAt: at(15, 30)},
						{Name: "test (1.27)", Status: "completed", Conclusion: example.conclusions[1], StartedAt: at(14, 25), EndedAt: at(16, 3)},
					}}

					require.Equal(t, example.state, group.State())
				})
			}
		})
	})

	t.Run("skipped", func(t *testing.T) {
		t.Run("a group whose jobs were all skipped is skipped", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "deploy (api)", Status: "completed", Conclusion: "skipped"},
				{Name: "deploy (invoices)", Status: "completed", Conclusion: "skipped"},
			}}

			require.True(t, group.Skipped())
		})

		t.Run("a group with a job that was not skipped is not skipped, also when that job is neutral", func(t *testing.T) {
			for _, conclusion := range []string{"neutral", "success", ""} {
				t.Run(conclusion, func(t *testing.T) {
					group := pipeline.JobGroup{Jobs: []pipeline.Job{
						{Name: "deploy (api)", Status: "completed", Conclusion: "skipped"},
						{Name: "deploy (invoices)", Status: "completed", Conclusion: conclusion},
					}}

					require.False(t, group.Skipped())
				})
			}
		})
	})

	t.Run("status", func(t *testing.T) {
		t.Run("the status of a group is the status of its first job that was not skipped", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "notify (slack)", Status: "completed", Conclusion: "skipped"},
				{Name: "notify (email)", Status: "pending"},
				{Name: "notify (pager)", Status: "queued"},
			}}

			require.Equal(t, "pending", group.Status())
		})

		t.Run("a group whose jobs were all skipped has no status", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "notify (slack)", Status: "completed", Conclusion: "skipped"},
				{Name: "notify (email)", Status: "completed", Conclusion: "skipped"},
			}}

			require.Empty(t, group.Status())
		})
	})

	t.Run("run time", func(t *testing.T) {
		t.Run("a group whose jobs completed runs from the earliest start to the latest end of its jobs", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "test (1.27, macos)", Status: "completed", Conclusion: "failure", StartedAt: at(14, 30), EndedAt: at(15, 0)},
				{Name: "test (1.26, linux)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 30)},
				{Name: "test (1.27, linux)", Status: "completed", Conclusion: "success", StartedAt: at(14, 25), EndedAt: at(16, 3)},
			}}

			runTime, ok := group.RunTime(at(30, 0))

			require.True(t, ok)
			require.Equal(t, time.Minute+43*time.Second, runTime)
		})

		t.Run("a skipped job does not count for the run time of its group", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "deploy (api)", Status: "completed", Conclusion: "skipped", StartedAt: at(14, 0), EndedAt: at(17, 0)},
				{Name: "deploy (invoices)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 30)},
			}}

			runTime, ok := group.RunTime(at(30, 0))

			require.True(t, ok)
			require.Equal(t, time.Minute+10*time.Second, runTime)
		})

		t.Run("while a job of the group has not completed, the run time goes from the earliest start of its started jobs to the time that the caller gives", func(t *testing.T) {
			groups := map[string]pipeline.JobGroup{
				"a job in progress": {Jobs: []pipeline.Job{
					{Name: "test (1.26)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 30)},
					{Name: "test (1.27)", Status: "in_progress", StartedAt: at(14, 25)},
				}},
				"a queued job that GitHub gives a start time": {Jobs: []pipeline.Job{
					{Name: "test (1.26)", Status: "queued", StartedAt: at(14, 0)},
					{Name: "test (1.27)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 30)},
				}},
			}
			for name, group := range groups {
				t.Run(name, func(t *testing.T) {
					runTime, ok := group.RunTime(at(16, 3))

					require.True(t, ok)
					require.Equal(t, time.Minute+43*time.Second, runTime)
				})
			}
		})

		t.Run("a group with no job that started and was not skipped has no run time", func(t *testing.T) {
			groups := map[string]pipeline.JobGroup{
				"queued jobs": {Jobs: []pipeline.Job{
					{Name: "test (1.26)", Status: "queued", StartedAt: at(14, 20)},
					{Name: "test (1.27)", Status: "waiting"},
				}},
				"skipped jobs": {Jobs: []pipeline.Job{
					{Name: "deploy (api)", Status: "completed", Conclusion: "skipped", StartedAt: at(14, 20), EndedAt: at(14, 20)},
					{Name: "deploy (invoices)", Status: "completed", Conclusion: "skipped", StartedAt: at(14, 25), EndedAt: at(14, 25)},
				}},
			}
			for name, group := range groups {
				t.Run(name, func(t *testing.T) {
					_, ok := group.RunTime(at(30, 0))

					require.False(t, ok)
				})
			}
		})
	})

	t.Run("wait time", func(t *testing.T) {
		t.Run("the wait time of a group is the longest wait time of its jobs", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "test (1.26)", Status: "completed", Conclusion: "success", CreatedAt: at(14, 13), StartedAt: at(14, 20), EndedAt: at(15, 30)},
				{Name: "test (1.27)", Status: "completed", Conclusion: "success", CreatedAt: at(14, 13), StartedAt: at(14, 25), EndedAt: at(16, 3)},
				{Name: "test (1.28)", Status: "completed", Conclusion: "success", CreatedAt: at(14, 13), StartedAt: at(14, 16), EndedAt: at(15, 0)},
			}}

			wait, ok := group.WaitTime(at(30, 0))

			require.True(t, ok)
			require.Equal(t, 12*time.Second, wait)
		})

		t.Run("a group with no job that has a wait time has none", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "deploy (api)", Status: "completed", Conclusion: "skipped", CreatedAt: at(14, 13), StartedAt: at(14, 20), EndedAt: at(14, 20)},
				{Name: "deploy (invoices)", Status: "completed", Conclusion: "success", StartedAt: at(14, 20), EndedAt: at(15, 30)},
			}}

			_, ok := group.WaitTime(at(30, 0))

			require.False(t, ok)
		})
	})

	t.Run("environment names", func(t *testing.T) {
		t.Run("the environment names of a group are the environments of its deploy jobs, each once with no regard to case in the spelling of its first job, in the order of the run", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "Deploy docs"},
				{Name: "Deploy api", Environment: "workers", MatrixValues: "api"},
				{Name: "Deploy eu", Environment: "staging", MatrixValues: "eu"},
				{Name: "Deploy invoices", Environment: "Workers", MatrixValues: "invoices"},
			}}

			require.Equal(t, []string{"workers", "staging"}, group.EnvironmentNames())
		})

		t.Run("a group with no deploy job has no environment names", func(t *testing.T) {
			group := pipeline.JobGroup{Jobs: []pipeline.Job{
				{Name: "test (1.26)", MatrixValues: "1.26"},
				{Name: "test (1.27)", MatrixValues: "1.27"},
			}}

			require.Empty(t, group.EnvironmentNames())
		})
	})
}
