//go:build unit

package layout_test

import (
	"fmt"
	"testing"
	"time"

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

		t.Run("a dashed line goes from the right side of each upstream run to the left side of its downstream run, and a solid line from the middle of the right side of the start point to each run of the first column", func(t *testing.T) {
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

		t.Run("each box of a run holds a box for each of its jobs, one under another in the order of the run, and is tall enough for them", func(t *testing.T) {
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

		t.Run("a run with no job gets a box with no box of a job", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{notify}, nil))

			require.Len(t, graph.RunBoxes, 1)
			require.Empty(t, graph.RunBoxes[0].JobBoxes)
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

func requireApart(t *testing.T, places []place) {
	t.Helper()
	for i, a := range places {
		for _, b := range places[i+1:] {
			apart := a.x+a.width <= b.x || b.x+b.width <= a.x || a.y+a.height <= b.y || b.y+b.height <= a.y
			require.True(t, apart, "%+v stands over %+v", a, b)
		}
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
