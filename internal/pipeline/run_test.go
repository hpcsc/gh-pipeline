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

	t.Run("waits for a concurrency group", func(t *testing.T) {
		t.Run("a run with the status pending waits for its concurrency group", func(t *testing.T) {
			run := pipeline.Run{Event: "push", Status: "pending", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "deploy-production"}}

			require.True(t, run.WaitsForConcurrencyGroup())
		})

		t.Run("a run with another status does not wait for its concurrency group", func(t *testing.T) {
			for _, status := range []string{"queued", "requested", "waiting", "in_progress", "completed"} {
				t.Run(status, func(t *testing.T) {
					run := pipeline.Run{Event: "push", Status: status, ConcurrencyGroup: &pipeline.ConcurrencyGroup{Name: "deploy-production"}}

					require.False(t, run.WaitsForConcurrencyGroup())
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

	t.Run("holder of a concurrency group", func(t *testing.T) {
		group := func(name string) *pipeline.ConcurrencyGroup {
			return &pipeline.ConcurrencyGroup{Name: name}
		}
		waitingRun := pipeline.Run{ID: 30433700, WorkflowName: "Deploy", Event: "push", HeadBranch: "main", Status: "pending", CreatedAt: started.Add(10 * time.Minute), ConcurrencyGroup: group("Deploy-Production")}

		t.Run("a run of the same group name with no regard to case holds the group of a waiting run while its status is in progress, queued or waiting, also on another branch", func(t *testing.T) {
			for _, status := range []string{"in_progress", "queued", "waiting"} {
				t.Run(status, func(t *testing.T) {
					holding := pipeline.Run{ID: 30433650, WorkflowName: "Deploy", Event: "push", HeadBranch: "release", Status: status, CreatedAt: started, ConcurrencyGroup: group("deploy-production")}

					holder, ok := waitingRun.HolderAmong([]pipeline.Run{holding})

					require.True(t, ok)
					require.Equal(t, pipeline.Holder{Run: holding}, holder)
				})
			}
		})

		t.Run("a job whose own group has the same name holds the group of a waiting run while its status is in progress, queued or waiting, also in a run of another group", func(t *testing.T) {
			for _, status := range []string{"in_progress", "queued", "waiting"} {
				t.Run(status, func(t *testing.T) {
					deployJob := pipeline.Job{ID: 86201102, Name: "deploy", Status: status, CreatedAt: started.Add(time.Minute), ConcurrencyGroup: group("deploy-production")}
					holding := pipeline.Run{ID: 30433650, WorkflowName: "Release", Event: "push", Status: "in_progress", CreatedAt: started, ConcurrencyGroup: group("release-main"), Jobs: []pipeline.Job{
						{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started},
						deployJob,
					}}

					holder, ok := waitingRun.HolderAmong([]pipeline.Run{holding})

					require.True(t, ok)
					require.Equal(t, pipeline.Holder{Run: holding, Job: &deployJob}, holder)
				})
			}
		})

		t.Run("a run or a job that is pending, requested or completed, or whose group has another name or no name, holds nothing", func(t *testing.T) {
			runs := map[string]pipeline.Run{
				"a pending run":                    {ID: 30433650, Status: "pending", CreatedAt: started, ConcurrencyGroup: group("deploy-production")},
				"a requested run":                  {ID: 30433650, Status: "requested", CreatedAt: started, ConcurrencyGroup: group("deploy-production")},
				"a completed run":                  {ID: 30433650, Status: "completed", Conclusion: "success", CreatedAt: started, ConcurrencyGroup: group("deploy-production")},
				"a run of another group":           {ID: 30433650, Status: "in_progress", CreatedAt: started, ConcurrencyGroup: group("deploy-staging")},
				"a run with no group":              {ID: 30433650, Status: "in_progress", CreatedAt: started},
				"a pending job":                    {ID: 30433650, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{{ID: 86201102, Status: "pending", ConcurrencyGroup: group("deploy-production")}}},
				"a completed job":                  {ID: 30433650, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{{ID: 86201102, Status: "completed", Conclusion: "success", ConcurrencyGroup: group("deploy-production")}}},
				"a job of another group":           {ID: 30433650, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{{ID: 86201102, Status: "in_progress", ConcurrencyGroup: group("deploy-staging")}}},
				"a job with no group in a run":     {ID: 30433650, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{{ID: 86201102, Status: "in_progress"}}},
				"a job whose group has no name":    {ID: 30433650, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{{ID: 86201102, Status: "in_progress", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Unknown: "inputs.region"}}}},
				"a run whose group has no name":    {ID: 30433650, Status: "in_progress", CreatedAt: started, ConcurrencyGroup: &pipeline.ConcurrencyGroup{Unknown: "inputs.region"}},
				"a run whose group is another one": {ID: 30433650, Status: "in_progress", CreatedAt: started, ConcurrencyGroup: group("deploy-production-eu")},
			}
			for name, run := range runs {
				t.Run(name, func(t *testing.T) {
					_, ok := waitingRun.HolderAmong([]pipeline.Run{run})

					require.False(t, ok)
				})
			}
		})

		t.Run("of more than one run and job that hold the group, the holder is the one that GitHub created last", func(t *testing.T) {
			deployJob := pipeline.Job{ID: 86201102, Name: "deploy", Status: "in_progress", CreatedAt: started.Add(8 * time.Minute), ConcurrencyGroup: group("deploy-production")}
			first := pipeline.Run{ID: 30433650, Status: "in_progress", CreatedAt: started, ConcurrencyGroup: group("deploy-production")}
			ofJob := pipeline.Run{ID: 30433640, Status: "in_progress", CreatedAt: started.Add(-time.Minute), ConcurrencyGroup: group("release-main"), Jobs: []pipeline.Job{deployJob}}
			second := pipeline.Run{ID: 30433660, Status: "queued", CreatedAt: started.Add(5 * time.Minute), ConcurrencyGroup: group("deploy-production")}

			holder, ok := waitingRun.HolderAmong([]pipeline.Run{first, ofJob, second})

			require.True(t, ok)
			require.Equal(t, pipeline.Holder{Run: ofJob, Job: &deployJob}, holder)
		})

		t.Run("of two runs that hold the group and that GitHub created at the same time, the holder is the one with the higher ID", func(t *testing.T) {
			lower := pipeline.Run{ID: 30433650, Status: "in_progress", CreatedAt: started, ConcurrencyGroup: group("deploy-production")}
			higher := pipeline.Run{ID: 30433660, Status: "queued", CreatedAt: started, ConcurrencyGroup: group("deploy-production")}
			newerFirst := pipeline.Run{ID: 30433640, Status: "in_progress", CreatedAt: started.Add(-time.Minute), ConcurrencyGroup: group("deploy-production")}

			holder, ok := waitingRun.HolderAmong([]pipeline.Run{lower, higher, newerFirst})

			require.True(t, ok)
			require.Equal(t, pipeline.Holder{Run: higher}, holder)
		})

		t.Run("of two jobs of one run that hold the group and that GitHub created at the same time, the holder is the one with the higher ID", func(t *testing.T) {
			lower := pipeline.Job{ID: 86201101, Name: "deploy (east)", Status: "in_progress", CreatedAt: started.Add(time.Minute), ConcurrencyGroup: group("deploy-production")}
			higher := pipeline.Job{ID: 86201103, Name: "deploy (west)", Status: "queued", CreatedAt: started.Add(time.Minute), ConcurrencyGroup: group("deploy-production")}
			older := pipeline.Job{ID: 86201102, Name: "deploy (south)", Status: "in_progress", CreatedAt: started, ConcurrencyGroup: group("deploy-production")}
			holding := pipeline.Run{ID: 30433650, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{lower, higher, older}}

			holder, ok := waitingRun.HolderAmong([]pipeline.Run{holding})

			require.True(t, ok)
			require.Equal(t, pipeline.Holder{Run: holding, Job: &higher}, holder)
		})

		t.Run("a waiting run never holds its own group, and no job of it does, also when the runs give it a status that holds", func(t *testing.T) {
			itself := waitingRun
			itself.Status = "in_progress"
			itself.Jobs = []pipeline.Job{{ID: 86201102, Name: "deploy", Status: "in_progress", ConcurrencyGroup: group("deploy-production")}}

			_, ok := waitingRun.HolderAmong([]pipeline.Run{itself})

			require.False(t, ok)
		})

		t.Run("a waiting run whose group has no name, or that has no group, has no holder, also beside runs whose group has no name", func(t *testing.T) {
			noName := &pipeline.ConcurrencyGroup{Unknown: "inputs.region"}
			others := []pipeline.Run{
				{ID: 30433650, Status: "in_progress", CreatedAt: started, ConcurrencyGroup: &pipeline.ConcurrencyGroup{Unknown: "inputs.region"}},
				{ID: 30433660, Status: "in_progress", CreatedAt: started, ConcurrencyGroup: &pipeline.ConcurrencyGroup{}},
			}
			for name, waitingGroup := range map[string]*pipeline.ConcurrencyGroup{"no name": noName, "no group": nil} {
				t.Run(name, func(t *testing.T) {
					waiting := waitingRun
					waiting.ConcurrencyGroup = waitingGroup

					_, ok := waiting.HolderAmong(others)

					require.False(t, ok)
				})
			}
		})

		t.Run("the holder of the group of a waiting job is another run of the same group name with no regard to case, or a job of another run", func(t *testing.T) {
			waitingJob := pipeline.Job{ID: 86201202, Name: "deploy", Status: "pending", CreatedAt: started.Add(10 * time.Minute), ConcurrencyGroup: group("Deploy-Production")}
			runOfJob := pipeline.Run{ID: 30433700, Status: "in_progress", CreatedAt: started.Add(9 * time.Minute), Jobs: []pipeline.Job{waitingJob}}
			holdingJob := pipeline.Job{ID: 86201102, Name: "deploy", Status: "in_progress", CreatedAt: started.Add(time.Minute), ConcurrencyGroup: group("deploy-production")}
			holdingRun := pipeline.Run{ID: 30433660, Status: "in_progress", CreatedAt: started.Add(2 * time.Minute), ConcurrencyGroup: group("deploy-production")}
			ofHoldingJob := pipeline.Run{ID: 30433650, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{holdingJob}}

			runHolder, runFound := runOfJob.HolderOfJobAmong(waitingJob, []pipeline.Run{runOfJob, holdingRun})
			jobHolder, jobFound := runOfJob.HolderOfJobAmong(waitingJob, []pipeline.Run{runOfJob, ofHoldingJob})

			require.Equal(t, []any{true, pipeline.Holder{Run: holdingRun}, true, pipeline.Holder{Run: ofHoldingJob, Job: &holdingJob}}, []any{runFound, runHolder, jobFound, jobHolder})
		})

		t.Run("another job of the run of a waiting job can hold the group of the job", func(t *testing.T) {
			waitingJob := pipeline.Job{ID: 86201202, Name: "deploy (west)", Status: "pending", CreatedAt: started.Add(time.Minute), ConcurrencyGroup: group("deploy-production")}
			holdingJob := pipeline.Job{ID: 86201201, Name: "deploy (east)", Status: "in_progress", CreatedAt: started.Add(time.Minute), ConcurrencyGroup: group("deploy-production")}
			runOfJob := pipeline.Run{ID: 30433700, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{holdingJob, waitingJob}}

			holder, ok := runOfJob.HolderOfJobAmong(waitingJob, []pipeline.Run{runOfJob})

			require.True(t, ok)
			require.Equal(t, pipeline.Holder{Run: runOfJob, Job: &holdingJob}, holder)
		})

		t.Run("a waiting job never holds its own group, also when the runs give it a status that holds, and its run does not hold the group of the job through its workflow-level group", func(t *testing.T) {
			waitingJob := pipeline.Job{ID: 86201202, Name: "deploy", Status: "pending", CreatedAt: started.Add(time.Minute), ConcurrencyGroup: group("deploy-production")}
			runOfJob := pipeline.Run{ID: 30433700, Status: "in_progress", CreatedAt: started, ConcurrencyGroup: group("deploy-production"), Jobs: []pipeline.Job{waitingJob}}
			asKept := runOfJob
			asKept.Jobs = []pipeline.Job{{ID: 86201202, Name: "deploy", Status: "in_progress", CreatedAt: started.Add(time.Minute), ConcurrencyGroup: group("deploy-production")}}

			_, ok := runOfJob.HolderOfJobAmong(waitingJob, []pipeline.Run{asKept})

			require.False(t, ok)
		})

		t.Run("a waiting job whose group has no name, or that has no group, has no holder, also beside jobs whose group has no name", func(t *testing.T) {
			others := []pipeline.Run{{ID: 30433650, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{
				{ID: 86201101, Status: "in_progress", ConcurrencyGroup: &pipeline.ConcurrencyGroup{Unknown: "inputs.region"}},
			}}}
			for name, waitingGroup := range map[string]*pipeline.ConcurrencyGroup{"no name": {Unknown: "inputs.region"}, "no group": nil} {
				t.Run(name, func(t *testing.T) {
					waitingJob := pipeline.Job{ID: 86201202, Name: "deploy", Status: "pending", ConcurrencyGroup: waitingGroup}
					runOfJob := pipeline.Run{ID: 30433700, Status: "in_progress", CreatedAt: started, Jobs: []pipeline.Job{waitingJob}}

					_, ok := runOfJob.HolderOfJobAmong(waitingJob, others)

					require.False(t, ok)
				})
			}
		})
	})

	t.Run("replacement", func(t *testing.T) {
		group := func(name string) *pipeline.ConcurrencyGroup {
			return &pipeline.ConcurrencyGroup{Name: name}
		}
		at := func(hour, minute, second int) time.Time {
			return time.Date(2026, 12, 3, hour, minute, second, 0, time.UTC)
		}
		cancelledInWait := func(id int64, createdAt, endedAt time.Time) pipeline.Run {
			return pipeline.Run{ID: id, WorkflowName: "Python CI", Event: "push", HeadBranch: "master", Status: "completed", Conclusion: "cancelled", CreatedAt: createdAt, StartedAt: createdAt, EndedAt: endedAt, ConcurrencyGroup: group("Python CI-refs/heads/master")}
		}
		ofGroup := func(id int64, name string, createdAt time.Time) pipeline.Run {
			return pipeline.Run{ID: id, WorkflowName: "Python CI", Event: "push", HeadBranch: "master", Status: "pending", CreatedAt: createdAt, ConcurrencyGroup: group(name)}
		}
		replaced := cancelledInWait(47090962199, at(10, 56, 0), at(10, 56, 12))

		t.Run("each run of PostHog/posthog that GitHub cancelled in its wait takes as its replacement the next run of its group, which GitHub created in the 2 seconds before its end", func(t *testing.T) {
			runs := []pipeline.Run{
				cancelledInWait(47090877663, at(10, 55, 29), at(10, 55, 40)),
				cancelledInWait(47090904232, at(10, 55, 39), at(10, 55, 51)),
				cancelledInWait(47090932459, at(10, 55, 49), at(10, 56, 2)),
				cancelledInWait(47090962199, at(10, 56, 0), at(10, 56, 12)),
				ofGroup(47090991426, "Python CI-refs/heads/master", at(10, 56, 11)),
			}

			replacements := map[int64]int64{}
			for _, run := range runs[:4] {
				replacement, ok := run.ReplacementAmong(runs)
				require.True(t, ok)
				replacements[run.ID] = replacement.ID
			}

			require.Equal(t, map[int64]int64{
				47090877663: 47090904232,
				47090904232: 47090932459,
				47090932459: 47090962199,
				47090962199: 47090991426,
			}, replacements)
		})

		t.Run("the replacement is the first run of the group by creation after the run, with no regard to the case of the name, in any state, and of two runs created at the same time the one with the lower ID", func(t *testing.T) {
			later := ofGroup(47090991440, "python ci-refs/heads/master", at(10, 56, 11))
			later.Status, later.Conclusion = "completed", "success"
			higherID := ofGroup(47090991430, "PYTHON CI-REFS/HEADS/MASTER", at(10, 56, 5))
			higherID.Status = "in_progress"
			lowerID := ofGroup(47090991420, "python ci-refs/heads/master", at(10, 56, 5))

			replacement, ok := replaced.ReplacementAmong([]pipeline.Run{later, higherID, lowerID})

			require.True(t, ok)
			require.Equal(t, lowerID, replacement)
		})

		t.Run("a run of the group created one minute before the end, at the end, or in the second of the creation of the run with a higher ID can replace it", func(t *testing.T) {
			longWait := cancelledInWait(47090962199, at(10, 50, 0), at(10, 56, 12))
			cases := map[string]struct {
				replaced  pipeline.Run
				candidate pipeline.Run
			}{
				"one minute before the end": {replaced: longWait, candidate: ofGroup(47090991426, "Python CI-refs/heads/master", at(10, 55, 12))},
				"at the end":                {replaced: replaced, candidate: ofGroup(47090991426, "Python CI-refs/heads/master", at(10, 56, 12))},
				"in the second of the creation with a higher ID": {replaced: replaced, candidate: ofGroup(47090991426, "Python CI-refs/heads/master", at(10, 56, 0))},
			}
			for name, given := range cases {
				t.Run(name, func(t *testing.T) {
					replacement, ok := given.replaced.ReplacementAmong([]pipeline.Run{given.candidate})

					require.True(t, ok)
					require.Equal(t, given.candidate, replacement)
				})
			}
		})

		t.Run("a run created more than one minute before the end, after the end, before the run, or in its second with a lower ID, a run of a group with another name or no name, a run with no group, the run itself, and a run whose job alone has the group do not replace it", func(t *testing.T) {
			longWait := cancelledInWait(47090962199, at(10, 50, 0), at(10, 56, 12))
			withJobOfGroup := ofGroup(47090991426, "Python CI-refs/pull/7/merge", at(10, 56, 5))
			withJobOfGroup.Jobs = []pipeline.Job{{ID: 144193336563, Name: "test", Status: "pending", ConcurrencyGroup: group("Python CI-refs/heads/master")}}
			withNoGroup := ofGroup(47090991426, "", at(10, 56, 5))
			withNoGroup.ConcurrencyGroup = nil
			itself := replaced
			itself.Status, itself.Conclusion = "pending", ""
			cases := map[string]struct {
				replaced  pipeline.Run
				candidate pipeline.Run
			}{
				"more than one minute before the end":           {replaced: longWait, candidate: ofGroup(47090991426, "Python CI-refs/heads/master", at(10, 55, 11))},
				"after the end":                                 {replaced: replaced, candidate: ofGroup(47090991426, "Python CI-refs/heads/master", at(10, 56, 13))},
				"before the run":                                {replaced: replaced, candidate: ofGroup(47090932459, "Python CI-refs/heads/master", at(10, 55, 59))},
				"in the second of the creation with a lower ID": {replaced: replaced, candidate: ofGroup(47090962190, "Python CI-refs/heads/master", at(10, 56, 0))},
				"a group with another name":                     {replaced: replaced, candidate: ofGroup(47090991426, "Python CI-refs/heads/main", at(10, 56, 5))},
				"a group with no name":                          {replaced: replaced, candidate: pipeline.Run{ID: 47090991426, Status: "pending", CreatedAt: at(10, 56, 5), ConcurrencyGroup: &pipeline.ConcurrencyGroup{Unknown: "inputs.region"}}},
				"no group":                                      {replaced: replaced, candidate: withNoGroup},
				"the run itself":                                {replaced: replaced, candidate: itself},
				"a job alone of the group":                      {replaced: replaced, candidate: withJobOfGroup},
			}
			for name, given := range cases {
				t.Run(name, func(t *testing.T) {
					_, ok := given.replaced.ReplacementAmong([]pipeline.Run{given.candidate})

					require.False(t, ok)
				})
			}
		})

		t.Run("a run with a job, a run that did not end cancelled, a run that has not completed, a run whose group has no name, and a run with no group have no replacement, also beside a run whose group has no name", func(t *testing.T) {
			candidates := []pipeline.Run{
				ofGroup(47090991426, "Python CI-refs/heads/master", at(10, 56, 11)),
				{ID: 47090991440, Status: "pending", CreatedAt: at(10, 56, 11), ConcurrencyGroup: &pipeline.ConcurrencyGroup{Unknown: "inputs.region"}},
			}
			withJob := replaced
			withJob.Jobs = []pipeline.Job{{ID: 144193336563, Name: "test", Status: "completed", Conclusion: "cancelled", CreatedAt: at(10, 56, 1)}}
			failed := replaced
			failed.Conclusion = "failure"
			pending := replaced
			pending.Status = "pending"
			noName := replaced
			noName.ConcurrencyGroup = &pipeline.ConcurrencyGroup{Unknown: "inputs.region"}
			noGroup := replaced
			noGroup.ConcurrencyGroup = nil
			runs := map[string]pipeline.Run{
				"a run with a job":                 withJob,
				"a run that did not end cancelled": failed,
				"a run that has not completed, also with the conclusion cancelled": pending,
				"a run whose group has no name":                                    noName,
				"a run with no group":                                              noGroup,
			}
			for name, run := range runs {
				t.Run(name, func(t *testing.T) {
					_, ok := run.ReplacementAmong(candidates)

					require.False(t, ok)
				})
			}
		})

		t.Run("the span in which GitHub created the replacement of a run starts one minute before its end, or at its creation when that is later, and ends at its end", func(t *testing.T) {
			longWait := cancelledInWait(47090962199, at(10, 50, 0), at(10, 56, 12))

			shortFrom, shortTo, shortOK := replaced.ReplacementSpan()
			longFrom, longTo, longOK := longWait.ReplacementSpan()

			require.Equal(t,
				[]any{at(10, 56, 0), at(10, 56, 12), true, at(10, 55, 12), at(10, 56, 12), true},
				[]any{shortFrom, shortTo, shortOK, longFrom, longTo, longOK})
		})

		t.Run("a run that can have no replacement has no span", func(t *testing.T) {
			withJob := replaced
			withJob.Jobs = []pipeline.Job{{ID: 144193336563, Name: "test", Status: "completed", Conclusion: "cancelled"}}
			noName := replaced
			noName.ConcurrencyGroup = &pipeline.ConcurrencyGroup{Unknown: "inputs.region"}
			for name, run := range map[string]pipeline.Run{"a run with a job": withJob, "a run whose group has no name": noName} {
				t.Run(name, func(t *testing.T) {
					_, _, ok := run.ReplacementSpan()

					require.False(t, ok)
				})
			}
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

	t.Run("step address", func(t *testing.T) {
		t.Run("a step of a job has the address of the job, #step:, the number of the step and :1", func(t *testing.T) {
			run := pipeline.Run{ID: 30433642, Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433642"}
			job := pipeline.Job{ID: 86200950, Name: "test", Status: "completed", Conclusion: "failure"}

			require.Equal(t, []string{
				"https://github.com/octo-org/payments/actions/runs/30433642/job/86200950#step:5:1",
				"https://github.com/octo-org/payments/actions/runs/30433642/job/86200950#step:2:1",
				"https://github.com/octo-org/payments/actions/runs/30433642/job/86200950#step:44:1",
			}, []string{
				run.StepURL(job, pipeline.Step{Number: 5, Name: "Run unit and integration tests"}),
				run.StepURL(job, pipeline.Step{Number: 2, Name: "Set up Go"}),
				run.StepURL(job, pipeline.Step{Number: 44, Name: "Post Run actions/checkout@v4"}),
			})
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

	t.Run("approval of a job", func(t *testing.T) {
		t.Run("a job takes the approval of its run whose environment is the environment of the job, with no regard to case", func(t *testing.T) {
			staging := pipeline.Approval{Environment: "staging", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}
			production := pipeline.Approval{
				Environment: "Production",
				Reviewers:   []pipeline.Reviewer{{Name: "hubot"}, {Name: "release-managers", Team: true}},
				Review:      &pipeline.Review{Approved: true, ReviewedBy: "hubot", Comment: "ship it", ReviewedAt: started.Add(4 * time.Minute)},
			}
			run := pipeline.Run{Approvals: []pipeline.Approval{staging, production}}

			approval, ok := run.ApprovalOf(pipeline.Job{ID: 86201101, Name: "deploy", Status: "waiting", Environment: "production"})

			require.True(t, ok)
			require.Equal(t, production, approval)
		})

		t.Run("a job with no environment takes no approval", func(t *testing.T) {
			run := pipeline.Run{Approvals: []pipeline.Approval{{Environment: "production"}}}

			_, ok := run.ApprovalOf(pipeline.Job{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"})

			require.False(t, ok)
		})

		t.Run("a job whose environment no approval of its run names takes no approval", func(t *testing.T) {
			run := pipeline.Run{Approvals: []pipeline.Approval{{Environment: "production"}}}

			_, ok := run.ApprovalOf(pipeline.Job{ID: 86201101, Name: "deploy", Status: "waiting", Environment: "staging"})

			require.False(t, ok)
		})

		t.Run("two jobs of one run with different environments each take the approval of their own environment, and two jobs with one environment take the same approval", func(t *testing.T) {
			east := pipeline.Approval{Environment: "production-east", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}
			west := pipeline.Approval{Environment: "production-west", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}}
			run := pipeline.Run{Approvals: []pipeline.Approval{east, west}}
			jobs := []pipeline.Job{
				{ID: 86201101, Name: "deploy (east)", Status: "waiting", Environment: "production-east", MatrixValues: "east"},
				{ID: 86201102, Name: "deploy (west)", Status: "waiting", Environment: "production-west", MatrixValues: "west"},
				{ID: 86201103, Name: "smoke (east)", Status: "waiting", Environment: "production-east", MatrixValues: "east"},
			}

			var approvals []pipeline.Approval
			for _, job := range jobs {
				approval, ok := run.ApprovalOf(job)
				require.True(t, ok)
				approvals = append(approvals, approval)
			}

			require.Equal(t, []pipeline.Approval{east, west, east}, approvals)
		})

		t.Run("a run with no approval gives no approval to any of its jobs", func(t *testing.T) {
			run := pipeline.Run{}

			_, ok := run.ApprovalOf(pipeline.Job{ID: 86201101, Name: "deploy", Status: "waiting", Environment: "production"})

			require.False(t, ok)
		})
	})

	t.Run("error annotations of a job", func(t *testing.T) {
		const runURL = "https://github.com/octo-org/payments/actions/runs/30433642"

		t.Run("each job takes the error annotations of its run whose job ID is its ID, with their count of the others", func(t *testing.T) {
			depguard := pipeline.Annotation{Message: "import 'github.com/pkg/errors' is not allowed", Path: "pkg/golinters/depguard/depguard.go", Line: 43, URL: "https://github.com/octo-org/payments/blob/9a8b7c6d/pkg/golinters/depguard/depguard.go#L43"}
			retry := pipeline.Annotation{Message: "TestRetry: expected 3 tries, got 1", Path: "internal/client/retry_test.go", Line: 88, URL: "https://github.com/octo-org/payments/blob/9a8b7c6d/internal/client/retry_test.go#L88"}
			lint := pipeline.Job{ID: 86200950, Name: "lint", Status: "completed", Conclusion: "failure"}
			test := pipeline.Job{ID: 86200951, Name: "test", Status: "completed", Conclusion: "failure"}
			run := pipeline.Run{URL: runURL, JobAnnotations: []pipeline.JobAnnotations{
				{JobID: 86200951, Annotations: []pipeline.Annotation{retry}},
				{JobID: 86200950, Annotations: []pipeline.Annotation{depguard}, More: 3},
			}}

			var annotations []pipeline.JobAnnotations
			for _, job := range []pipeline.Job{lint, test} {
				held, ok := run.AnnotationsOf(job)
				require.True(t, ok)
				annotations = append(annotations, held)
			}

			require.Equal(t, []pipeline.JobAnnotations{
				{JobID: 86200950, Annotations: []pipeline.Annotation{depguard}, More: 3},
				{JobID: 86200951, Annotations: []pipeline.Annotation{retry}},
			}, annotations)
		})

		t.Run("a job whose error annotations the board did not read takes none, also when the run holds the annotations of its other jobs", func(t *testing.T) {
			run := pipeline.Run{URL: runURL, JobAnnotations: []pipeline.JobAnnotations{
				{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}}},
			}}

			_, ok := run.AnnotationsOf(pipeline.Job{ID: 86200951, Name: "test", Status: "completed", Conclusion: "failure"})

			require.False(t, ok)
		})

		t.Run("a job whose read gave no error annotation takes a read with no annotation", func(t *testing.T) {
			run := pipeline.Run{URL: runURL, JobAnnotations: []pipeline.JobAnnotations{{JobID: 86200950}}}

			annotations, ok := run.AnnotationsOf(pipeline.Job{ID: 86200950, Name: "lint", Status: "completed", Conclusion: "failure"})

			require.True(t, ok)
			require.Equal(t, pipeline.JobAnnotations{JobID: 86200950}, annotations)
		})

		t.Run("an annotation that names a file keeps its address, and an annotation that names no file takes the address of the job on GitHub", func(t *testing.T) {
			run := pipeline.Run{URL: runURL, JobAnnotations: []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{
				{Message: "Process completed with exit code 1."},
				{Message: "import 'github.com/pkg/errors' is not allowed", Path: "pkg/golinters/depguard/depguard.go", Line: 43, URL: "https://github.com/octo-org/payments/blob/9a8b7c6d/pkg/golinters/depguard/depguard.go#L43"},
				{Message: "The operation was canceled."},
			}}}}

			annotations, ok := run.AnnotationsOf(pipeline.Job{ID: 86200950, Name: "lint", Status: "completed", Conclusion: "failure"})

			require.True(t, ok)
			require.Equal(t, []pipeline.Annotation{
				{Message: "Process completed with exit code 1.", URL: "https://github.com/octo-org/payments/actions/runs/30433642/job/86200950"},
				{Message: "import 'github.com/pkg/errors' is not allowed", Path: "pkg/golinters/depguard/depguard.go", Line: 43, URL: "https://github.com/octo-org/payments/blob/9a8b7c6d/pkg/golinters/depguard/depguard.go#L43"},
				{Message: "The operation was canceled.", URL: "https://github.com/octo-org/payments/actions/runs/30433642/job/86200950"},
			}, annotations.Annotations)
		})

		t.Run("a job takes its annotations with no change to the annotations that the run holds", func(t *testing.T) {
			run := pipeline.Run{URL: runURL, JobAnnotations: []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}}}}}

			_, ok := run.AnnotationsOf(pipeline.Job{ID: 86200950, Name: "lint", Status: "completed", Conclusion: "failure"})

			require.True(t, ok)
			require.Equal(t, []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}}}}, run.JobAnnotations)
		})

		t.Run("a run with no annotations gives none to any of its jobs", func(t *testing.T) {
			run := pipeline.Run{URL: runURL}

			_, ok := run.AnnotationsOf(pipeline.Job{ID: 86200950, Name: "lint", Status: "completed", Conclusion: "failure"})

			require.False(t, ok)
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

					require.True(t, runWith(job, approval).JobEndedWithNoApproval(job))
				})
			}
		})

		t.Run("a completed job whose run holds no approval of its environment did not end with no approval", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: ended, Environment: "production"}

			require.False(t, runWith(job, pipeline.Approval{Environment: "staging"}).JobEndedWithNoApproval(job))
		})

		t.Run("a completed job whose approval has an approving review did not end with no approval", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: ended, Environment: "production"}
			approval := pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: created.Add(time.Minute)}}

			require.False(t, runWith(job, approval).JobEndedWithNoApproval(job))
		})

		t.Run("a job that has not completed did not end with no approval", func(t *testing.T) {
			approval := pipeline.Approval{Environment: "production"}
			for _, status := range []string{"waiting", "queued", "in_progress"} {
				t.Run(status, func(t *testing.T) {
					job := pipeline.Job{Name: "deploy", Status: status, CreatedAt: created, StartedAt: created, Environment: "production"}

					require.False(t, runWith(job, approval).JobEndedWithNoApproval(job))
				})
			}
		})

		t.Run("a completed job that started after its creation did not end with no approval", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "failure", CreatedAt: created, StartedAt: created.Add(time.Second), EndedAt: ended, Environment: "production"}

			require.False(t, runWith(job, pipeline.Approval{Environment: "production"}).JobEndedWithNoApproval(job))
		})

		t.Run("a skipped job, and a job with no creation time, did not end with no approval", func(t *testing.T) {
			jobs := map[string]pipeline.Job{
				"skipped":          {Name: "deploy", Status: "completed", Conclusion: "skipped", CreatedAt: created, StartedAt: created, EndedAt: created, Environment: "production"},
				"no creation time": {Name: "deploy", Status: "completed", Conclusion: "cancelled", EndedAt: ended, Environment: "production"},
			}
			for name, job := range jobs {
				t.Run(name, func(t *testing.T) {
					require.False(t, runWith(job, pipeline.Approval{Environment: "production"}).JobEndedWithNoApproval(job))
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

					wait, ok := runWith(job, approval).ApprovalWaitTimeOf(job, created.Add(95*time.Second))

					require.True(t, ok)
					require.Equal(t, 95*time.Second, wait)
				})
			}
		})

		t.Run("a job that does not wait for approval, whose run holds no approval of its environment, has no wait for approval", func(t *testing.T) {
			jobs := map[string]pipeline.Job{
				"queued":                    {Name: "deploy", Status: "queued", CreatedAt: created, StartedAt: created, Environment: "production"},
				"cancelled at its creation": {Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: end, Environment: "production"},
			}
			for name, job := range jobs {
				t.Run(name, func(t *testing.T) {
					wait, ok := runWith(job, pipeline.Approval{Environment: "staging"}).ApprovalWaitTimeOf(job, now)

					require.False(t, ok)
					require.Zero(t, wait)
				})
			}
		})

		t.Run("a job that waits for approval waits from its creation to the time that the caller gives, also when its run holds no approval of its environment", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "waiting", CreatedAt: created, StartedAt: created, Environment: "production"}

			wait, ok := runWith(job, pipeline.Approval{Environment: "staging"}).ApprovalWaitTimeOf(job, created.Add(95*time.Second))

			require.True(t, ok)
			require.Equal(t, 95*time.Second, wait)
		})

		t.Run("a job that waits for approval, at the time of its creation, waited 0s for approval", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "waiting", CreatedAt: created, StartedAt: created, Environment: "production"}

			wait, ok := runWith(job, pipeline.Approval{Environment: "production"}).ApprovalWaitTimeOf(job, created)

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
					wait, ok := runWith(job, approved).ApprovalWaitTimeOf(job, now)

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

					wait, ok := runWith(job, approval).ApprovalWaitTimeOf(job, now)

					require.True(t, ok)
					require.Equal(t, end.Sub(created), wait)
				})
			}
		})

		t.Run("the wait for approval never goes past the start of a job that started after its creation", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: created, StartedAt: reviewed.Add(-2 * time.Second), EndedAt: end, Environment: "production"}

			wait, ok := runWith(job, approved).ApprovalWaitTimeOf(job, now)

			require.True(t, ok)
			require.Equal(t, 380*time.Second, wait)
		})

		t.Run("these jobs give no wait for approval, each for the cause that its name gives", func(t *testing.T) {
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
					wait, ok := runWith(given.job, given.approval).ApprovalWaitTimeOf(given.job, given.now)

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
					runnerWait, ok := runWith(job, approved).RunnerWaitTimeOf(job, end.Add(time.Hour))

					require.True(t, ok)
					require.Equal(t, 3*time.Second, runnerWait)
				})
			}
		})

		t.Run("a queued job with an approving review waits for a runner from the review to the time that the caller gives", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "queued", CreatedAt: created, StartedAt: created, Environment: "production"}

			runnerWait, ok := runWith(job, approved).RunnerWaitTimeOf(job, reviewed.Add(11*time.Second))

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
					wait, ok := runWith(job, pipeline.Approval{Environment: "production"}).RunnerWaitTimeOf(job, end.Add(time.Hour))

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
					_, ok := runWith(job, pipeline.Approval{Environment: "production"}).RunnerWaitTimeOf(job, end.Add(time.Hour))

					require.False(t, ok)
				})
			}
		})

		t.Run("a job that started at the time of its review waited 0s for a runner", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "in_progress", CreatedAt: created, StartedAt: reviewed, Environment: "production"}

			runnerWait, ok := runWith(job, approved).RunnerWaitTimeOf(job, end)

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
					runnerWait, ok := runWith(given.job, given.approval).RunnerWaitTimeOf(given.job, start.Add(time.Minute))

					require.True(t, ok)
					require.Equal(t, given.wait, runnerWait)
				})
			}
		})

		t.Run("a queued job whose review is after the time that the caller gives has no wait for a runner", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "queued", CreatedAt: created, StartedAt: created, Environment: "production"}

			runnerWait, ok := runWith(job, approved).RunnerWaitTimeOf(job, reviewed.Add(-time.Second))

			require.False(t, ok)
			require.Zero(t, runnerWait)
		})

		t.Run("a job takes the approval of its environment, with no regard to case, for its wait for a runner", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: created, StartedAt: created.Add(385 * time.Second), EndedAt: created.Add(10 * time.Minute), Environment: "production"}
			run := pipeline.Run{ID: 30433701, Jobs: []pipeline.Job{job}, Approvals: []pipeline.Approval{
				{Environment: "Production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: created.Add(382 * time.Second)}},
			}}

			wait, ok := run.RunnerWaitTimeOf(job, created.Add(time.Hour))

			require.True(t, ok)
			require.Equal(t, 3*time.Second, wait)
		})

		t.Run("a job with no approval of its environment in its run waits for a runner from its creation, also a job cancelled at its creation", func(t *testing.T) {
			jobs := map[string]struct {
				job  pipeline.Job
				wait time.Duration
			}{
				"started after its creation": {
					job:  pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: created, StartedAt: created.Add(385 * time.Second), EndedAt: created.Add(10 * time.Minute), Environment: "production"},
					wait: 385 * time.Second,
				},
				"cancelled at its creation": {
					job:  pipeline.Job{Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: created, StartedAt: created, EndedAt: created.Add(10 * time.Minute), Environment: "production"},
					wait: 0,
				},
			}
			for name, given := range jobs {
				t.Run(name, func(t *testing.T) {
					wait, ok := runWith(given.job, pipeline.Approval{Environment: "staging", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}).RunnerWaitTimeOf(given.job, created.Add(time.Hour))

					require.True(t, ok)
					require.Equal(t, given.wait, wait)
				})
			}
		})

		t.Run("a job that waits for approval has no wait for a runner, also when its run holds no approval of its environment", func(t *testing.T) {
			job := pipeline.Job{Name: "deploy", Status: "waiting", CreatedAt: created, StartedAt: created, Environment: "production"}

			wait, ok := runWith(job, pipeline.Approval{Environment: "staging", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}).RunnerWaitTimeOf(job, created.Add(385*time.Second))

			require.False(t, ok)
			require.Zero(t, wait)
		})
	})

	t.Run("job groups", func(t *testing.T) {
		t.Run("the jobs of one YAML key are one group in the order of the run, and each job with no YAML key is a group of its own, also two with one name", func(t *testing.T) {
			test := &pipeline.YAMLJob{Key: "test", Name: "test"}
			testGo := pipeline.Job{ID: 101, Name: "test (go)", YAMLJob: test, MatrixValues: "go"}
			publishDocs := pipeline.Job{ID: 102, Name: "Publish docs"}
			testJS := pipeline.Job{ID: 103, Name: "test (js)", YAMLJob: test, MatrixValues: "js"}
			publishDocsAgain := pipeline.Job{ID: 104, Name: "Publish docs"}
			testPy := pipeline.Job{ID: 105, Name: "test (py)", YAMLJob: test, MatrixValues: "py"}
			run := pipeline.Run{Jobs: []pipeline.Job{testGo, publishDocs, testJS, publishDocsAgain, testPy}}

			require.Equal(t, []pipeline.JobGroup{
				{YAMLJob: test, Jobs: []pipeline.Job{testGo, testJS, testPy}, Stage: 1},
				{Jobs: []pipeline.Job{publishDocs}, Stage: 1},
				{Jobs: []pipeline.Job{publishDocsAgain}, Stage: 1},
			}, run.JobGroups())
		})

		t.Run("the groups come in the order of their first jobs in the run, also when that is not the order of their keys", func(t *testing.T) {
			lint, build, test := keyedJob(101, "lint"), keyedJob(102, "build"), keyedJob(103, "test")
			run := pipeline.Run{Jobs: []pipeline.Job{lint, build, test}}

			require.Equal(t, []pipeline.JobGroup{
				{YAMLJob: lint.YAMLJob, Jobs: []pipeline.Job{lint}, Stage: 1},
				{YAMLJob: build.YAMLJob, Jobs: []pipeline.Job{build}, Stage: 1},
				{YAMLJob: test.YAMLJob, Jobs: []pipeline.Job{test}, Stage: 1},
			}, run.JobGroups())
		})

		t.Run("a group that needs no group of the run has stage 1, and any other group a stage one above the highest stage that it needs", func(t *testing.T) {
			pack, test := keyedJob(101, "package", "lint", "test"), keyedJob(102, "test", "build")
			lint, build := keyedJob(103, "lint"), keyedJob(104, "build")
			run := pipeline.Run{Jobs: []pipeline.Job{pack, test, lint, build}}

			require.Equal(t, []pipeline.JobGroup{
				{YAMLJob: pack.YAMLJob, Jobs: []pipeline.Job{pack}, Stage: 3},
				{YAMLJob: test.YAMLJob, Jobs: []pipeline.Job{test}, Stage: 2},
				{YAMLJob: lint.YAMLJob, Jobs: []pipeline.Job{lint}, Stage: 1},
				{YAMLJob: build.YAMLJob, Jobs: []pipeline.Job{build}, Stage: 1},
			}, run.JobGroups())
		})

		t.Run("a need of a key with no job in the run counts for nothing", func(t *testing.T) {
			build, notify, pack := keyedJob(101, "build"), keyedJob(102, "notify", "docs"), keyedJob(103, "package", "docs", "build")
			run := pipeline.Run{Jobs: []pipeline.Job{build, notify, pack}}

			require.Equal(t, []pipeline.JobGroup{
				{YAMLJob: build.YAMLJob, Jobs: []pipeline.Job{build}, Stage: 1},
				{YAMLJob: notify.YAMLJob, Jobs: []pipeline.Job{notify}, Stage: 1},
				{YAMLJob: pack.YAMLJob, Jobs: []pipeline.Job{pack}, Stage: 2},
			}, run.JobGroups())
		})

		t.Run("needs that name each other in a loop give each group of the loop a stage, with the need that closes the loop at stage 1", func(t *testing.T) {
			a, b, c, d := keyedJob(101, "a", "b"), keyedJob(102, "b", "a"), keyedJob(103, "c", "c"), keyedJob(104, "d", "a")
			run := pipeline.Run{Jobs: []pipeline.Job{a, b, c, d}}

			require.Equal(t, []pipeline.JobGroup{
				{YAMLJob: a.YAMLJob, Jobs: []pipeline.Job{a}, Stage: 3},
				{YAMLJob: b.YAMLJob, Jobs: []pipeline.Job{b}, Stage: 2},
				{YAMLJob: c.YAMLJob, Jobs: []pipeline.Job{c}, Stage: 2},
				{YAMLJob: d.YAMLJob, Jobs: []pipeline.Job{d}, Stage: 4},
			}, run.JobGroups())
		})

		t.Run("a run with no jobs has no job groups", func(t *testing.T) {
			require.Empty(t, pipeline.Run{}.JobGroups())
		})
	})
}

func keyedJob(id int64, yamlKey string, needs ...string) pipeline.Job {
	return pipeline.Job{ID: id, Name: yamlKey, YAMLJob: &pipeline.YAMLJob{Key: yamlKey, Name: yamlKey, Needs: needs}}
}

func runWith(job pipeline.Job, approvals ...pipeline.Approval) pipeline.Run {
	return pipeline.Run{ID: 30433701, Jobs: []pipeline.Job{job}, Approvals: approvals}
}
