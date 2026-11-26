//go:build unit

package layout_test

import (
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

	t.Run("place", func(t *testing.T) {
		t.Run("the start point stands at the left, and each run of the pipeline, downstream runs included, gets one box in one column to its right, in the order of creation", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{notify, deploy, codeQL, ci}, nil))

			require.Len(t, graph.StartPoints, 1)
			start := graph.StartPoints[0]
			require.Positive(t, start.Width)
			require.Positive(t, start.Height)
			require.Equal(t, []int64{12, 16, 13, 19}, runIDs(graph))
			for _, box := range graph.RunBoxes {
				require.Equal(t, graph.RunBoxes[0].X, box.X)
				require.Greater(t, box.X, start.X+start.Width)
			}
		})

		t.Run("the start point stands at the middle of the height of the column of boxes", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"four runs": pipeline.New(commit, []pipeline.Run{notify, deploy, codeQL, ci}, nil),
				"one run":   pipeline.New(commit, []pipeline.Run{ci}, nil),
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

		t.Run("a start point taller than the column of boxes stands at the top of the column", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{notify}, nil))

			require.Less(t, graph.RunBoxes[0].Height, graph.StartPoints[0].Height)
			require.Equal(t, graph.RunBoxes[0].Y, graph.StartPoints[0].Y)
		})

		t.Run("no two boxes of runs stand over each other or over the start point", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{notify, deploy, codeQL, ci}, nil))

			places := []place{startPlace(graph.StartPoints[0])}
			for _, box := range graph.RunBoxes {
				places = append(places, runPlace(box))
			}
			requireApart(t, places)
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

		t.Run("a line goes from the middle of the right side of the start point to the left side of the box of each run", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, []pipeline.Run{ci, codeQL, deploy}, nil))

			start := graph.StartPoints[0]
			require.Len(t, graph.Lines, len(graph.RunBoxes))
			for i, line := range graph.Lines {
				box := graph.RunBoxes[i]
				require.Equal(t, start.X+start.Width, line.FromX)
				require.InDelta(t, float64(start.Y)+float64(start.Height)/2, float64(line.FromY), 1)
				require.Equal(t, box.X, line.ToX)
				require.True(t, line.ToY > box.Y && line.ToY < box.Y+box.Height, "the line ends on the side of the box of %s", box.Run.WorkflowName)
			}
		})

		t.Run("the width and the height hold every start point and box with a margin", func(t *testing.T) {
			pipelines := map[string]pipeline.Pipeline{
				"a pipeline with runs at two depths": pipeline.New(commit, []pipeline.Run{ci, codeQL, deploy, notify}, nil),
				"a pipeline with one run":            pipeline.New(commit, []pipeline.Run{codeQL}, nil),
				"a pipeline with no run":             pipeline.New(commit, nil, nil),
			}
			for name, built := range pipelines {
				t.Run(name, func(t *testing.T) {
					graph := layout.Place(built)

					size := place{x: 0, y: 0, width: graph.Width, height: graph.Height}
					requireInsideWithMargin(t, startPlace(graph.StartPoints[0]), size)
					for _, box := range graph.RunBoxes {
						requireInsideWithMargin(t, runPlace(box), size)
					}
				})
			}
		})

		t.Run("a pipeline with no run gets the start point and no box or line", func(t *testing.T) {
			graph := layout.Place(pipeline.New(commit, nil, nil))

			require.Len(t, graph.StartPoints, 1)
			require.Empty(t, graph.RunBoxes)
			require.Empty(t, graph.Lines)
		})

		t.Run("the other runs on the SHA get no box", func(t *testing.T) {
			nightly := pipeline.Run{ID: 40, WorkflowName: "Nightly", Event: "schedule", Status: "completed", Conclusion: "failure", CreatedAt: pushed.Add(time.Hour)}

			graph := layout.Place(pipeline.New(commit, []pipeline.Run{nightly, ci}, nil))

			require.Equal(t, []int64{12}, runIDs(graph))
		})

		t.Run("the runs of a pipeline given in another order give the same graph", func(t *testing.T) {
			first := layout.Place(pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, codeQL}})
			second := layout.Place(pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{codeQL, ci}})

			require.Equal(t, first, second)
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
