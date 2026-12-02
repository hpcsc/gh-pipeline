//go:build unit

package layout_test

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/layout"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestTimeline(t *testing.T) {
	commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
	pushed := time.Date(2026, 11, 20, 9, 14, 0, 0, time.UTC)
	completedRun := func(id int64, name string, created, started, ended time.Duration, jobs ...pipeline.Job) pipeline.Run {
		return pipeline.Run{ID: id, WorkflowName: name, Event: "push", Status: "completed", Conclusion: "success",
			CreatedAt: pushed.Add(created), StartedAt: pushed.Add(started), EndedAt: pushed.Add(ended), Jobs: jobs}
	}
	completedJob := func(id int64, name string, created, started, ended time.Duration) pipeline.Job {
		return pipeline.Job{ID: id, Name: name, Status: "completed", Conclusion: "success",
			CreatedAt: pushed.Add(created), StartedAt: pushed.Add(started), EndedAt: pushed.Add(ended)}
	}

	t.Run("place on timeline", func(t *testing.T) {
		t.Run("the axis starts at the creation of the first run of the pipeline and ends at the last end of a run or a job, and another run on the SHA moves neither", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, 5*time.Second, 6*time.Minute, completedJob(101, "build", time.Second, 10*time.Second, 6*time.Minute))
			deploy := completedRun(13, "Deploy", 6*time.Minute+10*time.Second, 6*time.Minute+15*time.Second, 12*time.Minute,
				completedJob(131, "production", 6*time.Minute+11*time.Second, 6*time.Minute+20*time.Second, 12*time.Minute+30*time.Second))
			deploy.Event, deploy.UpstreamWorkflows = "workflow_run", []string{"CI"}
			nightly := completedRun(41, "Nightly", -time.Hour, -time.Hour, 20*time.Minute)
			nightly.Event = "schedule"

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{nightly, deploy, ci}, nil), pushed.Add(time.Hour))

			axis := float64(12*time.Minute + 30*time.Second)
			require.Equal(t, pushed, timeline.Start)
			require.Equal(t, []*layout.BarPart{
				{From: float64(5*time.Second) / axis, To: float64(6*time.Minute) / axis},
				{From: float64(6*time.Minute+15*time.Second) / axis, To: float64(12*time.Minute) / axis},
			}, runPartsOfRunBars(timeline))
			require.Equal(t, &layout.BarPart{From: float64(6*time.Minute+20*time.Second) / axis, To: 1}, timeline.RunBars[1].JobBars[0].RunPart)
		})

		t.Run("while a run has not completed, the axis ends at the time given", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "in_progress", CreatedAt: pushed, StartedAt: pushed.Add(5 * time.Second)}
			deploy := completedRun(13, "Deploy", time.Second, 2*time.Second, 3*time.Minute)

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci, deploy}, nil), pushed.Add(4*time.Minute))

			require.Equal(t, pushed, timeline.Start)
			axis := float64(4 * time.Minute)
			require.Equal(t, []*layout.BarPart{{From: float64(5*time.Second) / axis, To: 1}, {From: float64(2*time.Second) / axis, To: 0.75}}, runPartsOfRunBars(timeline))
		})

		t.Run("an axis shorter than one minute spans one minute", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, 2*time.Second, 20*time.Second)

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed.Add(time.Hour))

			axis := float64(time.Minute)
			require.Equal(t, []*layout.BarPart{{From: float64(2*time.Second) / axis, To: float64(20*time.Second) / axis}}, runPartsOfRunBars(timeline))
		})

		t.Run("a pipeline with no run has no tick and no bar", func(t *testing.T) {
			timeline := layout.PlaceOnTimeline(pipeline.New(commit, nil, nil), pushed)

			require.Equal(t, layout.Timeline{}, timeline)
		})

		t.Run("one tick stands at the start, and the others at each whole step after it, each at its share of the axis", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, time.Second, 13*time.Minute+10*time.Second)

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed.Add(time.Hour))

			axis := float64(13*time.Minute + 10*time.Second)
			require.Equal(t, []layout.Tick{
				{After: 0, Share: 0},
				{After: 2 * time.Minute, Share: float64(2*time.Minute) / axis},
				{After: 4 * time.Minute, Share: float64(4*time.Minute) / axis},
				{After: 6 * time.Minute, Share: float64(6*time.Minute) / axis},
				{After: 8 * time.Minute, Share: float64(8*time.Minute) / axis},
				{After: 10 * time.Minute, Share: float64(10*time.Minute) / axis},
				{After: 12 * time.Minute, Share: float64(12*time.Minute) / axis},
			}, timeline.Ticks)
		})

		t.Run("a tick at a whole step that is the end of the axis stands at the end", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, time.Second, 10*time.Minute)

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed.Add(time.Hour))

			require.Len(t, timeline.Ticks, 11)
			require.Equal(t, layout.Tick{After: 10 * time.Minute, Share: 1}, timeline.Ticks[10])
		})

		steps := []struct {
			axis time.Duration
			step time.Duration
		}{
			{axis: 10*time.Minute + 59*time.Second, step: time.Minute},
			{axis: 11 * time.Minute, step: 2 * time.Minute},
			{axis: 21*time.Minute + 59*time.Second, step: 2 * time.Minute},
			{axis: 22 * time.Minute, step: 5 * time.Minute},
			{axis: 54 * time.Minute, step: 5 * time.Minute},
			{axis: 55 * time.Minute, step: 10 * time.Minute},
			{axis: 109 * time.Minute, step: 10 * time.Minute},
			{axis: 110 * time.Minute, step: 15 * time.Minute},
			{axis: 164 * time.Minute, step: 15 * time.Minute},
			{axis: 165 * time.Minute, step: 30 * time.Minute},
			{axis: 329 * time.Minute, step: 30 * time.Minute},
			{axis: 330 * time.Minute, step: 60 * time.Minute},
			{axis: 659 * time.Minute, step: 60 * time.Minute},
			{axis: 660 * time.Minute, step: 120 * time.Minute},
			{axis: 1319 * time.Minute, step: 120 * time.Minute},
			{axis: 1320 * time.Minute, step: 240 * time.Minute},
			{axis: 2639 * time.Minute, step: 240 * time.Minute},
			{axis: 2640 * time.Minute, step: 360 * time.Minute},
		}
		for _, each := range steps {
			t.Run(fmt.Sprintf("an axis of %v has a tick at each %v after the start", each.axis, each.step), func(t *testing.T) {
				ci := completedRun(12, "CI", 0, time.Second, each.axis)

				timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed.Add(30*time.Hour))

				var want []time.Duration
				for after := time.Duration(0); after <= each.axis; after += each.step {
					want = append(want, after)
				}
				require.Equal(t, want, afterOfTicks(timeline))
			})
		}

		t.Run("an axis as long as a time.Duration holds, such as from a run with no creation time, has 10 ticks after the start at a whole multiple of 120 minutes", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "in_progress"}

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed)

			ticks := afterOfTicks(timeline)
			require.Len(t, ticks, 11)
			require.Zero(t, ticks[1]%(120*time.Minute))
			require.Greater(t, ticks[10], time.Duration(math.MaxInt64)-ticks[1])
		})

		t.Run("one run bar stands for each run of the pipeline at every depth in the order of creation, also a manual run and a run downstream of another run, and the other runs on the SHA and the runs downstream of them have none", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, time.Second, 6*time.Minute)
			codeQL := completedRun(16, "CodeQL", time.Second, 2*time.Second, 9*time.Minute)
			deploy := completedRun(13, "Deploy", 6*time.Minute+10*time.Second, 6*time.Minute+15*time.Second, 13*time.Minute)
			deploy.Event, deploy.UpstreamWorkflows = "workflow_run", []string{"CI"}
			release := completedRun(21, "Release", 20*time.Minute, 20*time.Minute, 24*time.Minute)
			release.Event = "workflow_dispatch"
			releaseNotes := completedRun(22, "Release notes", 24*time.Minute+10*time.Second, 24*time.Minute+10*time.Second, 25*time.Minute)
			releaseNotes.Event, releaseNotes.UpstreamWorkflows = "workflow_run", []string{"Release"}
			nightly := completedRun(41, "Nightly", 2*time.Minute, 2*time.Minute, 2*time.Minute+30*time.Second)
			nightly.Event = "schedule"
			nightlyReport := completedRun(42, "Nightly report", 3*time.Minute, 3*time.Minute, 4*time.Minute)
			nightlyReport.Event, nightlyReport.UpstreamWorkflows = "workflow_run", []string{"Nightly"}

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{releaseNotes, nightlyReport, release, deploy, nightly, codeQL, ci}, nil), pushed.Add(time.Hour))

			require.Equal(t, []int64{12, 16, 13, 21, 22}, runIDsOfBars(timeline))
		})

		t.Run("the job bars of a run are in the order of the run", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, time.Second, 6*time.Minute,
				completedJob(103, "lint", time.Second, 2*time.Second, time.Minute),
				completedJob(101, "build", time.Second, 2*time.Second, 2*time.Minute),
				completedJob(102, "test", time.Second, 3*time.Second, 3*time.Minute))
			deploy := completedRun(13, "Deploy", time.Second, 2*time.Second, 5*time.Minute,
				completedJob(132, "production", 2*time.Second, 3*time.Second, 5*time.Minute),
				completedJob(131, "staging", 2*time.Second, 3*time.Second, 4*time.Minute))

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci, deploy}, nil), pushed.Add(time.Hour))

			require.Equal(t, [][]int64{{103, 101, 102}, {132, 131}}, jobIDsOfBars(timeline))
		})

		t.Run("the run part of a completed run or job goes from its start to its end", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, 30*time.Second, 4*time.Minute, completedJob(101, "build", 10*time.Second, time.Minute, 3*time.Minute))
			deploy := completedRun(13, "Deploy", 5*time.Minute, 6*time.Minute, 10*time.Minute)

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci, deploy}, nil), pushed.Add(time.Hour))

			require.Equal(t, &layout.BarPart{From: 0.05, To: 0.4}, timeline.RunBars[0].RunPart)
			require.Equal(t, &layout.BarPart{From: 0.1, To: 0.3}, timeline.RunBars[0].JobBars[0].RunPart)
			require.Equal(t, &layout.BarPart{From: 0.6, To: 1}, timeline.RunBars[1].RunPart)
		})

		t.Run("the run part of a run or a job in progress goes from its start to the time given, at the end of the axis", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "in_progress", CreatedAt: pushed, StartedAt: pushed.Add(time.Minute),
				Jobs: []pipeline.Job{{ID: 101, Name: "build", Status: "in_progress", StartedAt: pushed.Add(2 * time.Minute)}}}

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed.Add(10*time.Minute))

			require.Equal(t, &layout.BarPart{From: 0.1, To: 1}, timeline.RunBars[0].RunPart)
			require.Equal(t, &layout.BarPart{From: 0.2, To: 1}, timeline.RunBars[0].JobBars[0].RunPart)
		})

		t.Run("a run or a job that has not started and a skipped job have no run part", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "in_progress", CreatedAt: pushed, StartedAt: pushed.Add(time.Minute),
				Jobs: []pipeline.Job{
					{ID: 101, Name: "queued", Status: "queued", CreatedAt: pushed.Add(time.Minute)},
					{ID: 102, Name: "skipped", Status: "completed", Conclusion: "skipped", CreatedAt: pushed.Add(time.Minute), StartedAt: pushed.Add(2 * time.Minute), EndedAt: pushed.Add(2 * time.Minute)},
					completedJob(103, "build", time.Minute, 2*time.Minute, 4*time.Minute),
				}}
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "push", Status: "queued", CreatedAt: pushed.Add(time.Second),
				Jobs: []pipeline.Job{{ID: 131, Name: "production", Status: "queued", CreatedAt: pushed.Add(time.Second)}}}

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci, deploy}, nil), pushed.Add(10*time.Minute))

			require.Equal(t, []*layout.BarPart{nil, nil, {From: 0.2, To: 0.4}}, runPartsOfJobBars(timeline.RunBars[0]))
			require.Nil(t, timeline.RunBars[1].RunPart)
			require.Equal(t, []*layout.BarPart{nil}, runPartsOfJobBars(timeline.RunBars[1]))
		})

		t.Run("the wait part of a job goes from its creation to its start, where its run part starts", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, 30*time.Second, 10*time.Minute, completedJob(101, "build", time.Minute, 3*time.Minute, 5*time.Minute))

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed.Add(time.Hour))

			job := timeline.RunBars[0].JobBars[0]
			require.Equal(t, &layout.BarPart{From: 0.1, To: 0.3}, job.WaitPart)
			require.Equal(t, &layout.BarPart{From: 0.3, To: 0.5}, job.RunPart)
		})

		t.Run("the wait part of a job that waits goes from its creation to the time given, at the end of the axis", func(t *testing.T) {
			ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "in_progress", CreatedAt: pushed, StartedAt: pushed.Add(time.Minute),
				Jobs: []pipeline.Job{{ID: 101, Name: "build", Status: "queued", CreatedAt: pushed.Add(8 * time.Minute)}}}

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed.Add(10*time.Minute))

			require.Equal(t, &layout.BarPart{From: 0.8, To: 1}, timeline.RunBars[0].JobBars[0].WaitPart)
		})

		t.Run("a job with no creation time, a skipped job and a job with no wait have no wait part", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, 30*time.Second, 10*time.Minute,
				pipeline.Job{ID: 101, Name: "no creation time", Status: "completed", Conclusion: "success", StartedAt: pushed.Add(3 * time.Minute), EndedAt: pushed.Add(4 * time.Minute)},
				pipeline.Job{ID: 102, Name: "skipped", Status: "completed", Conclusion: "skipped", CreatedAt: pushed.Add(time.Minute), StartedAt: pushed.Add(2 * time.Minute), EndedAt: pushed.Add(2 * time.Minute)},
				completedJob(103, "no wait", 3*time.Minute, 3*time.Minute, 4*time.Minute),
				completedJob(104, "waited", time.Minute, 2*time.Minute, 4*time.Minute),
			)

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed.Add(time.Hour))

			require.Equal(t, []*layout.BarPart{nil, nil, nil, {From: 0.1, To: 0.2}}, waitPartsOfJobBars(timeline.RunBars[0]))
		})

		t.Run("the approval part of a job goes from its creation to the time of its approving review, its wait part from there to its start, and its run part from its start", func(t *testing.T) {
			deploy := completedRun(13, "Deploy", 0, 30*time.Second, 10*time.Minute, pipeline.Job{ID: 131, Name: "production", Status: "completed", Conclusion: "success",
				CreatedAt: pushed.Add(time.Minute), StartedAt: pushed.Add(4 * time.Minute), EndedAt: pushed.Add(5 * time.Minute), Environment: "production"})
			deploy.Approvals = []pipeline.Approval{{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: pushed.Add(3 * time.Minute)}}}

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{deploy}, nil), pushed.Add(time.Hour))

			job := timeline.RunBars[0].JobBars[0]
			require.Equal(t, &layout.BarPart{From: 0.1, To: 0.3}, job.ApprovalPart)
			require.Equal(t, &layout.BarPart{From: 0.3, To: 0.4}, job.WaitPart)
			require.Equal(t, &layout.BarPart{From: 0.4, To: 0.5}, job.RunPart)
		})

		t.Run("the approval part of a job that waits for approval goes from its creation to the time given, at the end of the axis, and the job has no wait part and no run part, also when its run holds no approval of its environment", func(t *testing.T) {
			for name, approvals := range map[string][]pipeline.Approval{
				"approval":    {{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}},
				"no approval": nil,
			} {
				t.Run(name, func(t *testing.T) {
					deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "push", Status: "waiting", CreatedAt: pushed,
						Jobs:      []pipeline.Job{{ID: 131, Name: "production", Status: "waiting", CreatedAt: pushed.Add(8 * time.Minute), StartedAt: pushed.Add(8 * time.Minute), Environment: "production"}},
						Approvals: approvals}

					timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{deploy}, nil), pushed.Add(10*time.Minute))

					job := timeline.RunBars[0].JobBars[0]
					require.Equal(t, &layout.BarPart{From: 0.8, To: 1}, job.ApprovalPart)
					require.Nil(t, job.WaitPart)
					require.Nil(t, job.RunPart)
				})
			}
		})

		t.Run("a job that ended with no approval has an approval part from its creation to its end, and no wait part and no run part", func(t *testing.T) {
			for name, review := range map[string]*pipeline.Review{
				"rejected review": {ReviewedBy: "octocat", ReviewedAt: pushed.Add(5 * time.Minute)},
				"no review":       nil,
			} {
				t.Run(name, func(t *testing.T) {
					deploy := completedRun(13, "Deploy", 0, 30*time.Second, 10*time.Minute, pipeline.Job{ID: 131, Name: "production", Status: "completed", Conclusion: "cancelled",
						CreatedAt: pushed.Add(2 * time.Minute), StartedAt: pushed.Add(2 * time.Minute), EndedAt: pushed.Add(6 * time.Minute), Environment: "production"})
					deploy.Approvals = []pipeline.Approval{{Environment: "production", Review: review}}

					timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{deploy}, nil), pushed.Add(time.Hour))

					job := timeline.RunBars[0].JobBars[0]
					require.Equal(t, &layout.BarPart{From: 0.2, To: 0.6}, job.ApprovalPart)
					require.Nil(t, job.WaitPart)
					require.Nil(t, job.RunPart)
				})
			}
		})

		t.Run("a job with no approval, and a job whose approval gives no wait for approval, keep their wait part and their run part, and have no approval part", func(t *testing.T) {
			deploy := completedRun(13, "Deploy", 0, 30*time.Second, 10*time.Minute,
				pipeline.Job{ID: 131, Name: "staging", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Minute), StartedAt: pushed.Add(2 * time.Minute), EndedAt: pushed.Add(4 * time.Minute), Environment: "staging"},
				pipeline.Job{ID: 132, Name: "production", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Minute), StartedAt: pushed.Add(3 * time.Minute), EndedAt: pushed.Add(4 * time.Minute), Environment: "production"},
				pipeline.Job{ID: 133, Name: "cancelled at its creation", Status: "completed", Conclusion: "cancelled", CreatedAt: pushed.Add(5 * time.Minute), StartedAt: pushed.Add(5 * time.Minute), EndedAt: pushed.Add(7 * time.Minute)},
			)
			deploy.Approvals = []pipeline.Approval{{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat"}}}

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{deploy}, nil), pushed.Add(time.Hour))

			bar := timeline.RunBars[0]
			require.Equal(t, []*layout.BarPart{nil, nil, nil}, approvalPartsOfJobBars(bar))
			require.Equal(t, []*layout.BarPart{{From: 0.1, To: 0.2}, {From: 0.1, To: 0.3}, nil}, waitPartsOfJobBars(bar))
			require.Equal(t, []*layout.BarPart{{From: 0.2, To: 0.4}, {From: 0.3, To: 0.4}, {From: 0.5, To: 0.7}}, runPartsOfJobBars(bar))
		})

		t.Run("the approval part stays inside the axis and ends where the wait part or the run part of its job starts", func(t *testing.T) {
			deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "push", Status: "in_progress", CreatedAt: pushed, StartedAt: pushed.Add(30 * time.Second),
				Jobs: []pipeline.Job{
					{ID: 131, Name: "reviewed after its start", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Minute), StartedAt: pushed.Add(3 * time.Minute), EndedAt: pushed.Add(5 * time.Minute), Environment: "production"},
					{ID: 132, Name: "reviewed after the time given", Status: "queued", CreatedAt: pushed.Add(8 * time.Minute), StartedAt: pushed.Add(8 * time.Minute), Environment: "staging"},
					{ID: 133, Name: "created before the axis", Status: "in_progress", CreatedAt: pushed.Add(-time.Minute), StartedAt: pushed.Add(2 * time.Minute), Environment: "test"},
				},
				Approvals: []pipeline.Approval{
					{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: pushed.Add(4 * time.Minute)}},
					{Environment: "staging", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: pushed.Add(12 * time.Minute)}},
					{Environment: "test", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: pushed.Add(time.Minute)}},
				}}

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{deploy}, nil), pushed.Add(10*time.Minute))

			bar := timeline.RunBars[0]
			require.Equal(t, []*layout.BarPart{{From: 0.1, To: 0.3}, {From: 0.8, To: 1}, {From: 0, To: 0.1}}, approvalPartsOfJobBars(bar))
			require.Equal(t, []*layout.BarPart{nil, nil, {From: 0.1, To: 0.2}}, waitPartsOfJobBars(bar))
			require.Equal(t, []*layout.BarPart{{From: 0.3, To: 0.5}, nil, {From: 0.2, To: 1}}, runPartsOfJobBars(bar))
		})

		t.Run("each part stays inside the axis, and no part ends before it starts", func(t *testing.T) {
			ci := completedRun(12, "CI", 0, 30*time.Second, 10*time.Minute,
				completedJob(101, "created before the axis", -time.Minute, time.Minute, 2*time.Minute),
				pipeline.Job{ID: 102, Name: "still in progress", Status: "in_progress", CreatedAt: pushed.Add(8 * time.Minute), StartedAt: pushed.Add(9 * time.Minute)},
				completedJob(103, "ended before its start", 4*time.Minute, 5*time.Minute, 4*time.Minute),
			)

			timeline := layout.PlaceOnTimeline(pipeline.New(commit, []pipeline.Run{ci}, nil), pushed.Add(30*time.Minute))

			jobs := timeline.RunBars[0].JobBars
			require.Equal(t, &layout.BarPart{From: 0, To: 0.1}, jobs[0].WaitPart)
			require.Equal(t, &layout.BarPart{From: 0.9, To: 1}, jobs[1].RunPart)
			require.Equal(t, &layout.BarPart{From: 0.5, To: 0.5}, jobs[2].RunPart)
		})
	})
}

func afterOfTicks(timeline layout.Timeline) []time.Duration {
	var after []time.Duration
	for _, tick := range timeline.Ticks {
		after = append(after, tick.After)
	}
	return after
}

func runIDsOfBars(timeline layout.Timeline) []int64 {
	var ids []int64
	for _, bar := range timeline.RunBars {
		ids = append(ids, bar.Run.ID)
	}
	return ids
}

func jobIDsOfBars(timeline layout.Timeline) [][]int64 {
	var ids [][]int64
	for _, runBar := range timeline.RunBars {
		var jobIDs []int64
		for _, jobBar := range runBar.JobBars {
			jobIDs = append(jobIDs, jobBar.Job.ID)
		}
		ids = append(ids, jobIDs)
	}
	return ids
}

func runPartsOfRunBars(timeline layout.Timeline) []*layout.BarPart {
	var parts []*layout.BarPart
	for _, bar := range timeline.RunBars {
		parts = append(parts, bar.RunPart)
	}
	return parts
}

func runPartsOfJobBars(bar layout.RunBar) []*layout.BarPart {
	var parts []*layout.BarPart
	for _, job := range bar.JobBars {
		parts = append(parts, job.RunPart)
	}
	return parts
}

func waitPartsOfJobBars(bar layout.RunBar) []*layout.BarPart {
	var parts []*layout.BarPart
	for _, job := range bar.JobBars {
		parts = append(parts, job.WaitPart)
	}
	return parts
}

func approvalPartsOfJobBars(bar layout.RunBar) []*layout.BarPart {
	var parts []*layout.BarPart
	for _, job := range bar.JobBars {
		parts = append(parts, job.ApprovalPart)
	}
	return parts
}
