//go:build unit

package layout_test

import (
	"fmt"
	"slices"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/hpcsc/gh-pipeline/internal/layout"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestGraph(t *testing.T) {
	commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
	pushed := time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC)
	ci := pipeline.Run{ID: 12, WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", CreatedAt: pushed, EndedAt: pushed.Add(6 * time.Minute),
		Jobs: []pipeline.Job{{ID: 101, Name: "build"}, {ID: 102, Name: "test"}, {ID: 103, Name: "lint"}}}
	codeQL := pipeline.Run{ID: 16, WorkflowName: "CodeQL", Event: "push", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Second), EndedAt: pushed.Add(9 * time.Minute),
		Jobs: []pipeline.Job{{ID: 161, Name: "analyze"}}}
	deploy := pipeline.Run{ID: 13, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(6 * time.Minute), EndedAt: pushed.Add(13 * time.Minute), UpstreamWorkflows: []string{"CI"},
		Jobs: []pipeline.Job{{ID: 131, Name: "staging"}, {ID: 132, Name: "production"}}}
	notify := pipeline.Run{ID: 19, WorkflowName: "Notify", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(13*time.Minute + 30*time.Second), UpstreamWorkflows: []string{"Deploy"}}
	release := pipeline.Run{ID: 21, WorkflowName: "Release", Event: "workflow_dispatch", Actor: "octocat", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(20 * time.Minute), EndedAt: pushed.Add(24 * time.Minute),
		Jobs: []pipeline.Job{{ID: 211, Name: "publish"}, {ID: 212, Name: "tag"}, {ID: 213, Name: "announce"}}}
	releaseNotes := pipeline.Run{ID: 22, WorkflowName: "Release notes", Event: "workflow_run", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(24*time.Minute + 10*time.Second), EndedAt: pushed.Add(25 * time.Minute), UpstreamWorkflows: []string{"Release"},
		Jobs: []pipeline.Job{{ID: 221, Name: "write"}}}
	rollback := pipeline.Run{ID: 31, WorkflowName: "Rollback", Event: "workflow_dispatch", Actor: "mona", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(30 * time.Minute), EndedAt: pushed.Add(31 * time.Minute),
		Jobs: []pipeline.Job{{ID: 311, Name: "revert"}}}
	ciWith := func(jobs ...pipeline.Job) pipeline.Run {
		run := ci
		run.Jobs = jobs
		return run
	}

	t.Run("place", func(t *testing.T) {
		t.Run("the start point of the commit stands at the left, and each run that the commit started gets a box in the first column to its right, in the order of creation", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{codeQL, ci}, nil))

			require.Len(t, graph.StartPoints, 1)
			start := graph.StartPoints[0]
			require.Nil(t, start.Run)
			require.Positive(t, start.Width)
			require.Positive(t, start.Height)
			require.Equal(t, []int64{12, 16}, runIDs(graph))
			require.Equal(t, graph.RunBoxes[0].X, graph.RunBoxes[1].X)
			require.Greater(t, graph.RunBoxes[0].X, start.X+start.Width)
			require.Greater(t, graph.RunBoxes[1].Y, graph.RunBoxes[0].Y)
		})

		t.Run("a downstream run stands in the column to the right of its upstream run and not above it, and a chain three runs deep takes three columns", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{notify, deploy, codeQL, ci}, nil))

			boxes := boxesByName(graph)
			require.Equal(t, boxes["CI"].X, boxes["CodeQL"].X)
			require.Greater(t, boxes["Deploy"].X, boxes["CI"].X+boxes["CI"].Width)
			require.Greater(t, boxes["Notify"].X, boxes["Deploy"].X+boxes["Deploy"].Width)
			require.Equal(t, boxes["Deploy"].X-boxes["CI"].X, boxes["Notify"].X-boxes["Deploy"].X)
			require.GreaterOrEqual(t, boxes["Deploy"].Y, boxes["CI"].Y)
			require.GreaterOrEqual(t, boxes["Notify"].Y, boxes["Deploy"].Y)
		})

		t.Run("a downstream run of a run low in its column stands level with its upstream run, and not at the top of the band", func(t *testing.T) {
			scanReport := pipeline.Run{ID: 17, WorkflowName: "Scan report", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(9*time.Minute + 30*time.Second), UpstreamWorkflows: []string{"CodeQL"}}

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ci, codeQL, scanReport}, nil))

			boxes := boxesByName(graph)
			require.Greater(t, boxes["CodeQL"].Y, boxes["CI"].Y)
			require.Equal(t, boxes["CodeQL"].Y, boxes["Scan report"].Y)
		})

		t.Run("two downstream runs of one run stand one under the other in the next column, in the order of creation", func(t *testing.T) {
			docs := pipeline.Run{ID: 14, WorkflowName: "Docs", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(7 * time.Minute), UpstreamWorkflows: []string{"CI"}}

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{docs, deploy, ci}, nil))

			boxes := boxesByName(graph)
			require.Equal(t, []int64{12, 13, 14}, runIDs(graph))
			require.Equal(t, boxes["Deploy"].X, boxes["Docs"].X)
			require.Greater(t, boxes["Docs"].Y, boxes["Deploy"].Y+boxes["Deploy"].Height)
			require.ElementsMatch(t, []string{"start 0 to CI, solid", "CI to Deploy, dashed", "CI to Docs, dashed"}, linesOf(graph))
		})

		t.Run("a dashed line goes from the right side of each upstream run that the derived rule finds to the left side of its downstream run, and a solid line from the middle of the right side of the start point to each run of the first column", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ci, codeQL, deploy, notify}, nil))

			require.ElementsMatch(t, []string{
				"start 0 to CI, solid",
				"start 0 to CodeQL, solid",
				"CI to Deploy, dashed",
				"Deploy to Notify, dashed",
			}, linesOf(graph))
			start := graph.StartPoints[0]
			for _, line := range graph.Lines {
				if !line.Dashed {
					require.InDelta(t, float64(start.Y)+float64(start.Height)/2, float64(line.FromY), 1)
				}
			}
		})

		rerunCI := ci
		rerunCI.Attempt = 2
		rerunCI.EndedAt = pushed.Add(20 * time.Minute)
		links := []struct {
			runName string
			ci      pipeline.Run
			rule    pipeline.Rule
			kind    string
			lines   []string
		}{
			{runName: "Deploy after run 16", ci: ci, rule: pipeline.NamedInRunName, kind: "solid", lines: []string{"start 0 to CI, solid", "start 0 to CodeQL, solid", "CodeQL to Deploy, solid"}},
			{runName: "Deploy", ci: ci, rule: pipeline.EndedLast, kind: "dashed", lines: []string{"start 0 to CI, solid", "start 0 to CodeQL, solid", "CI to Deploy, dashed"}},
			{runName: "Deploy after run 99", ci: ci, rule: pipeline.EndedLast, kind: "dashed", lines: []string{"start 0 to CI, solid", "start 0 to CodeQL, solid", "CI to Deploy, dashed"}},
			{runName: "Deploy", ci: rerunCI, rule: pipeline.EarlierAttempt, kind: "dashed", lines: []string{"start 0 to CI, solid", "start 0 to CodeQL, solid", "CI to Deploy, dashed"}},
		}
		for _, link := range links {
			t.Run("the line to a downstream run with the run name "+link.runName+" and the rule "+string(link.rule)+" is "+link.kind, func(t *testing.T) {
				downstream := deploy
				downstream.RunName = link.runName

				graph := layout.Place(pipeline.New(commit, []pipeline.Run{link.ci, codeQL, downstream}, nil))

				require.Equal(t, link.rule, boxesByName(graph)["Deploy"].Run.Rule)
				require.ElementsMatch(t, link.lines, linesOf(graph))
			})
		}

		t.Run("each manual run at the top level has a start point of its own, which carries the run, below the band of the commit, with a solid line to its box, and the runs downstream of it stay in its band", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{rollback, releaseNotes, release, deploy, ci}, nil))

			require.Len(t, graph.StartPoints, 3)
			require.Nil(t, graph.StartPoints[0].Run)
			require.Equal(t, int64(21), graph.StartPoints[1].Run.ID)
			require.Equal(t, int64(31), graph.StartPoints[2].Run.ID)
			require.ElementsMatch(t, []string{
				"start 0 to CI, solid",
				"CI to Deploy, dashed",
				"start 1 to Release, solid",
				"Release to Release notes, dashed",
				"start 2 to Rollback, solid",
			}, linesOf(graph))
			commitBand := bandOf(graph, 0, "CI", "Deploy")
			releaseBand := bandOf(graph, 1, "Release", "Release notes")
			rollbackBand := bandOf(graph, 2, "Rollback")
			require.LessOrEqual(t, commitBand.y+commitBand.height, releaseBand.y)
			require.LessOrEqual(t, releaseBand.y+releaseBand.height, rollbackBand.y)
		})

		t.Run("a band whose start point is taller than its runs ends below its start point, so the next band does not stand over it", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{notify, rollback}, nil))

			commitBand := bandOf(graph, 0, "Notify")
			rollbackBand := bandOf(graph, 1, "Rollback")
			require.Greater(t, graph.StartPoints[0].Height, graph.RunBoxes[0].Height)
			require.LessOrEqual(t, commitBand.y+commitBand.height, rollbackBand.y)
		})

		t.Run("a band of a manual run with runs downstream of it does not move the start point or the runs of the commit", func(t *testing.T) {
			alone := layout.Place(pipeline.New(commit, []pipeline.Run{ci, deploy}, nil))

			withManualRun := layout.Place(pipeline.New(commit, []pipeline.Run{ci, deploy, release, releaseNotes}, nil))

			require.Equal(t, alone.StartPoints[0], withManualRun.StartPoints[0])
			require.Equal(t, boxesByName(alone)["CI"], boxesByName(withManualRun)["CI"])
			require.Equal(t, boxesByName(alone)["Deploy"], boxesByName(withManualRun)["Deploy"])
		})

		t.Run("a run at the top level that is not manual, such as a workflow_run run with no upstream run on the commit, starts from the start point of the commit", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{codeQL, deploy}, nil))

			require.Len(t, graph.StartPoints, 1)
			require.ElementsMatch(t, []string{"start 0 to CodeQL, solid", "start 0 to Deploy, solid"}, linesOf(graph))
		})

		t.Run("the start point stands at the middle of the height of the first column of its band", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"two runs": pipeline.New(commit, []pipeline.Run{codeQL, ci}, nil),
				"one run":  pipeline.New(commit, []pipeline.Run{ci}, nil),
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					graph := layout.Place(built)

					start := graph.StartPoints[0]
					first, last := graph.RunBoxes[0], graph.RunBoxes[len(graph.RunBoxes)-1]
					require.InDelta(t, float64(first.Y+last.Y+last.Height)/2, float64(start.Y)+float64(start.Height)/2, 1)
				})
			}
		})

		t.Run("a start point taller than the first column of its band stands at the top of the band", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{notify}, nil))

			require.Less(t, graph.RunBoxes[0].Height, graph.StartPoints[0].Height)
			require.Equal(t, graph.RunBoxes[0].Y, graph.StartPoints[0].Y)
		})

		t.Run("no two boxes of runs or start points stand over each other, also when a start point is taller than the runs of its band", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"a pipeline with runs in each band":                      pipeline.New(commit, []pipeline.Run{notify, deploy, codeQL, ci, release, releaseNotes, rollback}, nil),
				"a pipeline whose commit band holds one run with no job": pipeline.New(commit, []pipeline.Run{notify, rollback}, nil),
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					graph := layout.Place(built)

					var places []place
					for _, start := range graph.StartPoints {
						places = append(places, startPlace(start))
					}
					for _, box := range graph.RunBoxes {
						places = append(places, runPlace(box))
					}
					requireApart(t, places)
				})
			}
		})

		t.Run("each job with no YAML job gets a box of its own, one under another in the order of the run, inside the box of its run", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ci, deploy}, nil))

			require.Equal(t, [][][]pipeline.Job{
				{{ci.Jobs[0]}, {ci.Jobs[1]}, {ci.Jobs[2]}},
				{{deploy.Jobs[0]}, {deploy.Jobs[1]}},
			}, jobsOfBoxes(graph))
			for _, box := range graph.RunBoxes {
				var jobPlaces []place
				for i, job := range box.JobBoxes {
					require.Positive(t, job.Width)
					require.Positive(t, job.Height)
					requireInside(t, jobPlace(job), runPlace(box))
					if i > 0 {
						require.Greater(t, job.Y, box.JobBoxes[i-1].Y)
					}
					jobPlaces = append(jobPlaces, jobPlace(job))
				}
				requireApart(t, jobPlaces)
			}
		})

		t.Run("a job with no YAML job stands in a box of its own in the first column, with no line", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(
				keyedJob(101, "build"),
				pipeline.Job{ID: 102, Name: "Publish docs"},
				keyedJob(103, "test", "build"),
				pipeline.Job{ID: 104, Name: "Publish docs"},
			)}, nil))

			box := graph.RunBoxes[0]
			require.Equal(t, map[string]int{"build": 0, "Publish docs": 0, "test": 1}, columnsOf(box))
			require.Len(t, box.JobBoxes, 4)
			require.Equal(t, []string{"build to test, solid"}, jobLinesOf(box))
		})

		t.Run("the jobs of a run with the same YAML key share one box, in the order of the run", func(t *testing.T) {
			test := &pipeline.YAMLJob{Key: "test", Name: "test"}
			testGo := pipeline.Job{ID: 101, Name: "test (go)", YAMLJob: test, MatrixValues: "go"}
			build := keyedJob(102, "build")
			testJS := pipeline.Job{ID: 103, Name: "test (js)", YAMLJob: test, MatrixValues: "js"}
			lint := pipeline.Job{ID: 104, Name: "lint"}
			testPy := pipeline.Job{ID: 105, Name: "test (py)", YAMLJob: test, MatrixValues: "py"}

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(testGo, build, testJS, lint, testPy)}, nil))

			require.Equal(t, [][][]pipeline.Job{{{testGo, testJS, testPy}, {build}, {lint}}}, jobsOfBoxes(graph))
			var yamlJobs []*pipeline.YAMLJob
			for _, box := range graph.RunBoxes[0].JobBoxes {
				yamlJobs = append(yamlJobs, box.YAMLJob)
			}
			require.Equal(t, []*pipeline.YAMLJob{test, build.YAMLJob, nil}, yamlJobs)
		})

		t.Run("a box whose jobs need no job of the run stands in the first column, any other box one column to the right of the deepest box that it needs, and a need of a key with no job in the run counts for nothing", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(
				keyedJob(101, "build"),
				keyedJob(102, "lint"),
				keyedJob(103, "test", "build"),
				keyedJob(104, "package", "lint", "docs", "test"),
				keyedJob(105, "notify", "docs"),
				keyedJob(106, "deploy", "build"),
			)}, nil))

			box := graph.RunBoxes[0]
			require.Equal(t, map[string]int{"build": 0, "lint": 0, "notify": 0, "test": 1, "deploy": 1, "package": 2}, columnsOf(box))
			requireSideBySide(t, box)
			requireEvenMargins(t, box)
		})

		t.Run("a solid line goes from the right side of each box that a box needs to the left side of that box", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(
				keyedJob(101, "build"),
				keyedJob(102, "lint"),
				keyedJob(103, "test", "build"),
				keyedJob(104, "package", "test", "lint", "docs"),
				keyedJob(105, "deploy", "build"),
			)}, nil))

			require.ElementsMatch(t, []string{
				"build to test, solid",
				"test to package, solid",
				"lint to package, solid",
				"build to deploy, solid",
			}, jobLinesOf(graph.RunBoxes[0]))
		})

		t.Run("the boxes of one column follow the order of their first jobs in the run, and no two boxes stand over each other, also below a box of many jobs", func(t *testing.T) {
			jobs := []pipeline.Job{keyedJob(101, "lint")}
			for i := range 12 {
				jobs = append(jobs, pipeline.Job{ID: int64(110 + i), Name: fmt.Sprintf("e2e (%d)", i), YAMLJob: &pipeline.YAMLJob{Key: "e2e", Name: "e2e"}})
			}
			jobs = append(jobs, keyedJob(102, "build"), keyedJob(103, "docs", "build"), keyedJob(104, "test", "build"), keyedJob(105, "test", "build"))

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(jobs...)}, nil))

			box := graph.RunBoxes[0]
			boxes := jobBoxesByName(box)
			require.Equal(t, map[string]int{"lint": 0, "e2e (0)": 0, "build": 0, "docs": 1, "test": 1}, columnsOf(box))
			require.Less(t, boxes["lint"].Y, boxes["e2e (0)"].Y)
			require.Less(t, boxes["e2e (0)"].Y, boxes["build"].Y)
			require.Less(t, boxes["docs"].Y, boxes["test"].Y)
			var places []place
			for _, job := range box.JobBoxes {
				requireInside(t, jobPlace(job), runPlace(box))
				places = append(places, jobPlace(job))
			}
			requireApart(t, places)
		})

		t.Run("a box of more than one job holds the icon of each job in rows, in the order of the run, inside the box, and a box of one job has none", func(t *testing.T) {
			var e2e []pipeline.Job
			for i := range 23 {
				e2e = append(e2e, pipeline.Job{ID: int64(110 + i), Name: fmt.Sprintf("e2e (%d)", i), YAMLJob: &pipeline.YAMLJob{Key: "e2e", Name: "e2e"}})
			}

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(append([]pipeline.Job{keyedJob(101, "build")}, e2e...)...)}, nil))

			build, matrix := graph.RunBoxes[0].JobBoxes[0], graph.RunBoxes[0].JobBoxes[1]
			require.Empty(t, build.Icons)
			var jobs []pipeline.Job
			var places []place
			for i, icon := range matrix.Icons {
				jobs = append(jobs, icon.Job)
				require.Positive(t, icon.Width)
				require.Positive(t, icon.Height)
				requireInside(t, iconPlace(icon), jobPlace(matrix))
				if i > 0 {
					previous := matrix.Icons[i-1]
					require.True(t, icon.Y > previous.Y || icon.Y == previous.Y && icon.X > previous.X, "icon %d does not follow icon %d", i, i-1)
				}
				places = append(places, iconPlace(icon))
			}
			require.Equal(t, e2e, jobs)
			requireApart(t, places)
			require.Greater(t, matrix.Icons[len(matrix.Icons)-1].Y, matrix.Icons[0].Y)
		})

		t.Run("a box of more than one job ends below its last row of icons, with no room for one more row", func(t *testing.T) {
			for _, count := range []int{2, 20, 21} {
				t.Run(fmt.Sprintf("%d jobs", count), func(t *testing.T) {
					var e2e []pipeline.Job
					for i := range count {
						e2e = append(e2e, pipeline.Job{ID: int64(110 + i), Name: fmt.Sprintf("e2e (%d)", i), YAMLJob: &pipeline.YAMLJob{Key: "e2e", Name: "e2e"}})
					}

					graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(e2e...)}, nil))

					matrix := graph.RunBoxes[0].JobBoxes[0]
					last := matrix.Icons[len(matrix.Icons)-1]
					requireInside(t, iconPlace(last), jobPlace(matrix))
					require.Less(t, matrix.Y+matrix.Height-(last.Y+last.Height), last.Height)
				})
			}
		})

		t.Run("the box of a run is wide and tall enough for its columns, and the runs and bands of the graph make room for it", func(t *testing.T) {
			wideCI := ciWith(keyedJob(101, "build"), keyedJob(102, "test", "build"), keyedJob(103, "package", "test"), keyedJob(104, "lint"))
			wideDeploy := deploy
			wideDeploy.Jobs = []pipeline.Job{keyedJob(131, "staging"), keyedJob(132, "production", "staging")}
			wideRelease := release
			wideRelease.Jobs = []pipeline.Job{keyedJob(211, "publish"), keyedJob(212, "announce", "publish")}

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{wideCI, codeQL, wideDeploy, wideRelease, releaseNotes}, nil))

			var places []place
			for _, start := range graph.StartPoints {
				places = append(places, startPlace(start))
			}
			size := place{x: 0, y: 0, width: graph.Width, height: graph.Height}
			for _, box := range graph.RunBoxes {
				for _, job := range box.JobBoxes {
					requireInside(t, jobPlace(job), runPlace(box))
				}
				requireInsideWithMargin(t, runPlace(box), size)
				places = append(places, runPlace(box))
			}
			requireApart(t, places)
			boxes := boxesByName(graph)
			require.Greater(t, boxes["Deploy"].X, boxes["CI"].X+boxes["CI"].Width)
			for _, box := range graph.RunBoxes {
				requireEvenMargins(t, box)
			}
			commitBand := bandOf(graph, 0, "CI", "CodeQL", "Deploy")
			releaseBand := bandOf(graph, 1, "Release", "Release notes")
			require.LessOrEqual(t, commitBand.y+commitBand.height, releaseBand.y)
		})

		t.Run("needs that name each other in a loop do not stop the layout, and the label of each line of the loop stands inside the box of its run", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(
				keyedJob(101, "a", "b"),
				keyedJob(102, "b", "a"),
				keyedJob(103, "c", "c"),
				keyedJob(104, "d", "a"),
			)}, nil))

			box := graph.RunBoxes[0]
			var places []place
			for _, job := range box.JobBoxes {
				requireInside(t, jobPlace(job), runPlace(box))
				places = append(places, jobPlace(job))
			}
			require.Len(t, box.JobBoxes, 4)
			requireApart(t, places)
			require.Len(t, box.Lines, 4)
			for _, line := range box.Lines {
				requireInside(t, labelPlace(line, "from YAML"), runPlace(box))
			}
		})

		t.Run("the label of a line of a loop that goes back to the last box of a column stands inside the box of its run", func(t *testing.T) {
			jobs := []pipeline.Job{keyedJob(101, "setup")}
			for i := range 10 {
				jobs = append(jobs, keyedJob(int64(110+i), fmt.Sprintf("check %d", i), "setup"))
			}
			jobs = append(jobs, keyedJob(120, "a", "b"), keyedJob(121, "b", "a"))

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(jobs...)}, nil))

			box := graph.RunBoxes[0]
			boxes := jobBoxesByName(box)
			require.Equal(t, 2, columnsOf(box)["a"])
			require.Equal(t, 1, columnsOf(box)["b"])
			require.Greater(t, boxes["b"].Y, boxes["check 9"].Y)
			for _, line := range box.Lines {
				requireInside(t, labelPlace(line, "from YAML"), runPlace(box))
			}
		})

		t.Run("the label of a line from a start point, and of a line from an upstream run, stands at the middle of the line", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ci, codeQL, deploy, notify, release, releaseNotes}, nil))

			require.Len(t, graph.Lines, 6)
			for _, line := range graph.Lines {
				require.InDelta(t, float64(line.FromX+line.ToX)/2, float64(line.LabelX), 1)
				require.InDelta(t, float64(line.FromY+line.ToY)/2, float64(line.LabelY), 1)
			}
		})

		t.Run("the label of a line from an upstream run narrower than its column stands on the line in the gap between the two columns, and not over a wider box of the column", func(t *testing.T) {
			scan := pipeline.Run{ID: 15, WorkflowName: "Scan", Event: "push", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(-time.Second), EndedAt: pushed.Add(4 * time.Minute),
				Jobs: []pipeline.Job{{ID: 151, Name: "scan"}}}
			wideCI := ciWith(keyedJob(101, "build"), keyedJob(102, "test", "build"), keyedJob(103, "package", "test"), keyedJob(104, "lint"), keyedJob(105, "docs"), keyedJob(106, "format"))
			var reportJobs []pipeline.Job
			for i := range 10 {
				reportJobs = append(reportJobs, pipeline.Job{ID: int64(170 + i), Name: fmt.Sprintf("report %d", i)})
			}
			scanReport := pipeline.Run{ID: 17, WorkflowName: "Scan report", Event: "workflow_run", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(5 * time.Minute), EndedAt: pushed.Add(8 * time.Minute), UpstreamWorkflows: []string{"Scan"}, Jobs: reportJobs}
			scanUpload := pipeline.Run{ID: 18, WorkflowName: "Scan upload", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(5*time.Minute + 10*time.Second), UpstreamWorkflows: []string{"Scan"}}

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{scan, wideCI, scanReport, scanUpload}, nil))

			boxes := boxesByName(graph)
			require.Less(t, boxes["Scan"].Width, boxes["CI"].Width)
			upload := lineTo(t, graph, "Scan upload")
			requireOnTheLine(t, upload)
			requireApart(t, []place{labelPlace(upload, "earlier attempt"), runPlace(boxes["CI"])})
			require.LessOrEqual(t, boxes["CI"].X+boxes["CI"].Width, upload.LabelX-labelWidth("earlier attempt")/2)
		})

		t.Run("the label of a line of a need stands on the line, at the middle of the gap to the left of the box that needs, also when the line crosses a column of boxes", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ciWith(
				keyedJob(101, "build"),
				keyedJob(102, "lint"),
				keyedJob(103, "test", "build"),
				keyedJob(104, "package", "test", "lint"),
			)}, nil))

			box := graph.RunBoxes[0]
			jobs := jobBoxesByName(box)
			require.ElementsMatch(t, []string{"build to test, solid", "test to package, solid", "lint to package, solid"}, jobLinesOf(box))
			gapMiddles := map[string]float64{
				"test":    float64(jobs["build"].X+jobs["build"].Width+jobs["test"].X) / 2,
				"package": float64(jobs["test"].X+jobs["test"].Width+jobs["package"].X) / 2,
			}
			for _, line := range box.Lines {
				to := "test"
				if line.ToX == jobs["package"].X {
					to = "package"
				}
				requireOnTheLine(t, line)
				require.InDelta(t, gapMiddles[to], float64(line.LabelX), 1)
			}
		})

		t.Run("no label stands inside the box of a run, the box of a job or a start point, and each label has half its width free on each side inside its gap", func(t *testing.T) {
			scan := pipeline.Run{ID: 15, WorkflowName: "Scan", Event: "push", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(-time.Second), EndedAt: pushed.Add(4 * time.Minute),
				Jobs: []pipeline.Job{{ID: 151, Name: "scan"}}}
			wideCI := ciWith(keyedJob(101, "build"), keyedJob(102, "lint"), keyedJob(103, "test", "build"), keyedJob(104, "package", "test", "lint", "build"), keyedJob(105, "docs"), keyedJob(106, "format"))
			var reportJobs []pipeline.Job
			for i := range 10 {
				reportJobs = append(reportJobs, pipeline.Job{ID: int64(170 + i), Name: fmt.Sprintf("report %d", i)})
			}
			scanReport := pipeline.Run{ID: 17, WorkflowName: "Scan report", Event: "workflow_run", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(5 * time.Minute), EndedAt: pushed.Add(8 * time.Minute), UpstreamWorkflows: []string{"Scan"}, Jobs: reportJobs}
			scanUpload := pipeline.Run{ID: 18, WorkflowName: "Scan upload", Event: "workflow_run", Status: "queued", CreatedAt: pushed.Add(5*time.Minute + 10*time.Second), UpstreamWorkflows: []string{"Scan"}}
			wideRelease := release
			wideRelease.Jobs = []pipeline.Job{keyedJob(211, "publish"), keyedJob(212, "announce", "publish")}

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{scan, wideCI, scanReport, scanUpload, deploy, notify, wideRelease, releaseNotes, rollback}, nil))

			var boxPlaces []place
			for _, start := range graph.StartPoints {
				boxPlaces = append(boxPlaces, startPlace(start))
			}
			for _, box := range graph.RunBoxes {
				boxPlaces = append(boxPlaces, runPlace(box))
			}
			require.Len(t, graph.Lines, 9)
			for _, line := range graph.Lines {
				label := labelPlace(line, "earlier attempt")
				requireApart(t, append([]place{label}, boxPlaces...))
				require.LessOrEqual(t, label.x+label.width, line.ToX)
			}
			var needLines int
			for _, box := range graph.RunBoxes {
				var jobPlaces []place
				for _, job := range box.JobBoxes {
					jobPlaces = append(jobPlaces, jobPlace(job))
				}
				for _, line := range box.Lines {
					needLines++
					label := labelPlace(line, "from YAML")
					requireInside(t, label, runPlace(box))
					requireApart(t, append([]place{label}, jobPlaces...))
					require.LessOrEqual(t, label.x+label.width, line.ToX)
				}
			}
			require.Equal(t, 5, needLines)
		})

		t.Run("the gap between two columns of job boxes holds the label from YAML, and the gap between two columns of runs, and between a start point and its first column, holds the label earlier attempt", func(t *testing.T) {
			wideCI := ciWith(keyedJob(101, "build"), keyedJob(102, "test", "build"))

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{wideCI, deploy}, nil))

			boxes := boxesByName(graph)
			jobs := jobBoxesByName(boxes["CI"])
			start := graph.StartPoints[0]
			require.GreaterOrEqual(t, jobs["test"].X-(jobs["build"].X+jobs["build"].Width), labelWidth("from YAML"))
			require.GreaterOrEqual(t, boxes["CI"].X-(start.X+start.Width), labelWidth("earlier attempt"))
			require.GreaterOrEqual(t, boxes["Deploy"].X-(boxes["CI"].X+boxes["CI"].Width), labelWidth("earlier attempt"))
		})

		t.Run("a line to a run carries that run, a line from an upstream run also carries the upstream run, and a line of a need carries no run", func(t *testing.T) {
			keyedCI := ciWith(keyedJob(101, "build"), keyedJob(102, "test", "build"))
			namedDeploy := deploy
			namedDeploy.RunName = "Deploy after run 12"

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{keyedCI, codeQL, namedDeploy, notify, release, releaseNotes}, nil))

			var links []string
			for i, name := range linesOf(graph) {
				link := "no run"
				if runLink := graph.Lines[i].RunLink; runLink != nil {
					upstream := "no upstream run"
					if runLink.Upstream != nil {
						upstream = fmt.Sprintf("%d", runLink.Upstream.ID)
					}
					link = fmt.Sprintf("%s to %d, %q", upstream, runLink.Run.ID, runLink.Run.Rule)
				}
				links = append(links, name+": "+link)
			}
			require.ElementsMatch(t, []string{
				`start 0 to CI, solid: no upstream run to 12, ""`,
				`start 0 to CodeQL, solid: no upstream run to 16, ""`,
				`CI to Deploy, solid: 12 to 13, "named in run name"`,
				`Deploy to Notify, dashed: 13 to 19, "ended last"`,
				`start 1 to Release, solid: no upstream run to 21, ""`,
				`Release to Release notes, dashed: 21 to 22, "ended last"`,
			}, links)
			ciBox := boxesByName(graph)["CI"]
			require.Len(t, ciBox.Lines, 1)
			require.Nil(t, ciBox.Lines[0].RunLink)
		})

		t.Run("a run with no job gets a box with no box of a job", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{notify}, nil))

			require.Len(t, graph.RunBoxes, 1)
			require.Empty(t, graph.RunBoxes[0].JobBoxes)
			require.Positive(t, graph.RunBoxes[0].Width)
			require.Positive(t, graph.RunBoxes[0].Height)
		})

		t.Run("the width and the height hold every start point and box with a margin", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"a pipeline with a chain three runs deep":                pipeline.New(commit, []pipeline.Run{ci, codeQL, deploy, notify}, nil),
				"a pipeline with manual runs":                            pipeline.New(commit, []pipeline.Run{ci, release, releaseNotes, rollback}, nil),
				"a pipeline whose last band is a manual run with no job": pipeline.New(commit, []pipeline.Run{ci, {ID: 41, WorkflowName: "Smoke test", Event: "workflow_dispatch", Actor: "mona", Status: "queued", CreatedAt: pushed.Add(time.Hour)}}, nil),
				"a pipeline with one run":                                pipeline.New(commit, []pipeline.Run{codeQL}, nil),
				"a pipeline with no run":                                 pipeline.New(commit, nil, nil),
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					graph := layout.Place(built)

					size := place{x: 0, y: 0, width: graph.Width, height: graph.Height}
					for _, start := range graph.StartPoints {
						requireInsideWithMargin(t, startPlace(start), size)
					}
					for _, box := range graph.RunBoxes {
						requireInsideWithMargin(t, runPlace(box), size)
					}
				})
			}
		})

		t.Run("a pipeline with no run gets the start point of the commit and no box or line", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, nil, nil))

			require.Len(t, graph.StartPoints, 1)
			require.Empty(t, graph.RunBoxes)
			require.Empty(t, graph.Lines)
		})

		t.Run("the other runs on the SHA get no box, and neither do the runs downstream of them", func(t *testing.T) {
			nightly := pipeline.Run{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "failure", CreatedAt: pushed.Add(time.Hour), EndedAt: pushed.Add(time.Hour + time.Minute)}
			nightlyReport := pipeline.Run{ID: 41, WorkflowName: "Nightly report", Event: "workflow_run", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(time.Hour + 2*time.Minute), UpstreamWorkflows: []string{"Nightly"}}

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{nightlyReport, nightly, ci}, nil))

			require.Equal(t, []int64{12}, runIDs(graph))
		})

		t.Run("the runs of a pipeline, and the runs downstream of a run, given in another order give the same graph", func(t *testing.T) {
			docs := pipeline.Run{ID: 14, WorkflowName: "Docs", Event: "workflow_run", Status: "completed", Conclusion: "success", CreatedAt: pushed.Add(7 * time.Minute)}
			ciInOrder, ciInReverse := ci, ci
			ciInOrder.Downstream = []pipeline.Run{deploy, docs}
			ciInReverse.Downstream = []pipeline.Run{docs, deploy}

			first := layout.Place(pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ciInOrder, codeQL}})
			second := layout.Place(pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{codeQL, ciInReverse}})

			require.Equal(t, placesByName(first), placesByName(second))
		})
	})
}

type place struct {
	x, y, width, height int
}

func startPlace(start layout.StartPoint) place {
	return place{x: start.X, y: start.Y, width: start.Width, height: start.Height}
}

func runPlace(box layout.RunBox) place {
	return place{x: box.X, y: box.Y, width: box.Width, height: box.Height}
}

func jobPlace(box layout.JobBox) place {
	return place{x: box.X, y: box.Y, width: box.Width, height: box.Height}
}

func iconPlace(icon layout.Icon) place {
	return place{x: icon.X, y: icon.Y, width: icon.Width, height: icon.Height}
}

// the page writes a label in at most two lines of 11px text, and each character is at most 7 pixels wide
const labelCharacterWidth, labelHeight = 7, 26

func labelWidth(label string) int {
	return labelCharacterWidth * utf8.RuneCountInString(label)
}

func labelPlace(line layout.Line, label string) place {
	width := labelWidth(label)
	return place{x: line.LabelX - width/2, y: line.LabelY - labelHeight/2, width: width, height: labelHeight}
}

func requireOnTheLine(t *testing.T, line layout.Line) {
	t.Helper()
	require.Greater(t, line.LabelX, line.FromX)
	require.Less(t, line.LabelX, line.ToX)
	y := float64(line.FromY) + float64(line.ToY-line.FromY)*float64(line.LabelX-line.FromX)/float64(line.ToX-line.FromX)
	require.InDelta(t, y, float64(line.LabelY), 1, "the label of %+v is not on the line", line)
}

func lineTo(t *testing.T, graph layout.Graph, run string) layout.Line {
	t.Helper()
	box := boxesByName(graph)[run]
	for _, line := range graph.Lines {
		if line.ToX == box.X && line.ToY > box.Y && line.ToY < box.Y+box.Height {
			return line
		}
	}
	require.Fail(t, "no line goes to "+run)
	return layout.Line{}
}

func requireApart(t *testing.T, places []place) {
	t.Helper()
	for i, a := range places {
		for _, b := range places[i+1:] {
			apart := a.x+a.width <= b.x || b.x+b.width <= a.x || a.y+a.height <= b.y || b.y+b.height <= a.y
			require.True(t, apart, "%+v stands over %+v", a, b)
		}
	}
}

func requireEvenMargins(t *testing.T, box layout.RunBox) {
	t.Helper()
	left, right, bottom := box.X+box.Width, box.X, box.Y
	for _, job := range box.JobBoxes {
		left = min(left, job.X)
		right = max(right, job.X+job.Width)
		bottom = max(bottom, job.Y+job.Height)
	}
	margins := []int{left - box.X, box.X + box.Width - right, box.Y + box.Height - bottom}
	require.Equal(t, []int{margins[0], margins[0], margins[0]}, margins, "the margins at the left, the right and the bottom of %s", box.Run.WorkflowName)
}

func requireSideBySide(t *testing.T, box layout.RunBox) {
	t.Helper()
	var xs []int
	for _, job := range box.JobBoxes {
		if !slices.Contains(xs, job.X) {
			xs = append(xs, job.X)
		}
	}
	slices.Sort(xs)
	for i := 1; i < len(xs); i++ {
		require.Less(t, xs[i]-xs[i-1], 2*box.JobBoxes[0].Width, "an empty column stands between two columns")
	}
}

func requireInside(t *testing.T, inner, outer place) {
	t.Helper()
	inside := inner.x >= outer.x && inner.y >= outer.y && inner.x+inner.width <= outer.x+outer.width && inner.y+inner.height <= outer.y+outer.height
	require.True(t, inside, "%+v is not inside %+v", inner, outer)
}

func requireInsideWithMargin(t *testing.T, inner, outer place) {
	t.Helper()
	inside := inner.x > outer.x && inner.y > outer.y && inner.x+inner.width < outer.x+outer.width && inner.y+inner.height < outer.y+outer.height
	require.True(t, inside, "%+v is not inside %+v with a margin", inner, outer)
}

func boxesByName(graph layout.Graph) map[string]layout.RunBox {
	boxes := map[string]layout.RunBox{}
	for _, box := range graph.RunBoxes {
		boxes[box.Run.WorkflowName] = box
	}
	return boxes
}

func bandOf(graph layout.Graph, startPoint int, runs ...string) place {
	start := graph.StartPoints[startPoint]
	top, bottom := start.Y, start.Y+start.Height
	boxes := boxesByName(graph)
	for _, name := range runs {
		top = min(top, boxes[name].Y)
		bottom = max(bottom, boxes[name].Y+boxes[name].Height)
	}
	return place{x: start.X, y: top, width: graph.Width, height: bottom - top}
}

func linesOf(graph layout.Graph) []string {
	var lines []string
	for _, line := range graph.Lines {
		from, to := "nothing", "nothing"
		for i, start := range graph.StartPoints {
			if line.FromX == start.X+start.Width && line.FromY > start.Y && line.FromY < start.Y+start.Height {
				from = fmt.Sprintf("start %d", i)
			}
		}
		for _, box := range graph.RunBoxes {
			if line.FromX == box.X+box.Width && line.FromY > box.Y && line.FromY < box.Y+box.Height {
				from = box.Run.WorkflowName
			}
			if line.ToX == box.X && line.ToY > box.Y && line.ToY < box.Y+box.Height {
				to = box.Run.WorkflowName
			}
		}
		kind := "solid"
		if line.Dashed {
			kind = "dashed"
		}
		lines = append(lines, from+" to "+to+", "+kind)
	}
	return lines
}

func placesByName(graph layout.Graph) map[string]place {
	places := map[string]place{}
	for _, box := range graph.RunBoxes {
		places[box.Run.WorkflowName] = runPlace(box)
	}
	for i, start := range graph.StartPoints {
		places[fmt.Sprintf("start %d", i)] = startPlace(start)
	}
	places["graph"] = place{width: graph.Width, height: graph.Height}
	return places
}

func runIDs(graph layout.Graph) []int64 {
	var ids []int64
	for _, box := range graph.RunBoxes {
		ids = append(ids, box.Run.ID)
	}
	return ids
}

func keyedJob(id int64, yamlKey string, needs ...string) pipeline.Job {
	return pipeline.Job{ID: id, Name: yamlKey, YAMLJob: &pipeline.YAMLJob{Key: yamlKey, Name: yamlKey, Needs: needs}}
}

func jobBoxesByName(box layout.RunBox) map[string]layout.JobBox {
	boxes := map[string]layout.JobBox{}
	for _, job := range box.JobBoxes {
		boxes[job.Jobs[0].Name] = job
	}
	return boxes
}

func columnsOf(box layout.RunBox) map[string]int {
	var xs []int
	for _, job := range box.JobBoxes {
		if !slices.Contains(xs, job.X) {
			xs = append(xs, job.X)
		}
	}
	slices.Sort(xs)
	columns := map[string]int{}
	for _, job := range box.JobBoxes {
		columns[job.Jobs[0].Name] = slices.Index(xs, job.X)
	}
	return columns
}

func jobLinesOf(box layout.RunBox) []string {
	var lines []string
	for _, line := range box.Lines {
		from, to := "nothing", "nothing"
		for _, job := range box.JobBoxes {
			if line.FromX == job.X+job.Width && line.FromY > job.Y && line.FromY < job.Y+job.Height {
				from = job.Jobs[0].Name
			}
			if line.ToX == job.X && line.ToY > job.Y && line.ToY < job.Y+job.Height {
				to = job.Jobs[0].Name
			}
		}
		kind := "solid"
		if line.Dashed {
			kind = "dashed"
		}
		lines = append(lines, from+" to "+to+", "+kind)
	}
	return lines
}

func jobsOfBoxes(graph layout.Graph) [][][]pipeline.Job {
	var jobs [][][]pipeline.Job
	for _, box := range graph.RunBoxes {
		var ofRun [][]pipeline.Job
		for _, job := range box.JobBoxes {
			ofRun = append(ofRun, job.Jobs)
		}
		jobs = append(jobs, ofRun)
	}
	return jobs
}
