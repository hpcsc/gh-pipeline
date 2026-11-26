package layout

import (
	"slices"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

const (
	margin           = 24
	startPointWidth  = 180
	startPointHeight = 104
	bandGap          = 40
	runGapX          = 110
	runGapY          = 24
	runPadding       = 12
	runHead          = 58
	runHeadMiddle    = 23
	jobWidth         = 188
	jobHeight        = 48
	jobGap           = 10
)

type StartPoint struct {
	X      int
	Y      int
	Width  int
	Height int
	Run    *pipeline.Run
}

type JobBox struct {
	Jobs   []pipeline.Job
	X      int
	Y      int
	Width  int
	Height int
}

type RunBox struct {
	Run      pipeline.Run
	X        int
	Y        int
	Width    int
	Height   int
	JobBoxes []JobBox
}

func newRunBox(run pipeline.Run, x, y int) RunBox {
	box := RunBox{
		Run:    run,
		X:      x,
		Y:      y,
		Width:  runPadding + jobWidth + runPadding,
		Height: runHead + len(run.Jobs)*(jobHeight+jobGap) - jobGap + runPadding,
	}
	for i, job := range run.Jobs {
		box.JobBoxes = append(box.JobBoxes, JobBox{
			Jobs:   []pipeline.Job{job},
			X:      x + runPadding,
			Y:      y + runHead + i*(jobHeight+jobGap),
			Width:  jobWidth,
			Height: jobHeight,
		})
	}
	return box
}

type Line struct {
	FromX  int
	FromY  int
	ToX    int
	ToY    int
	Dashed bool
}

type Graph struct {
	Width       int
	Height      int
	StartPoints []StartPoint
	RunBoxes    []RunBox
	Lines       []Line
}

func Place(p pipeline.Pipeline) Graph {
	var commitRuns, manualRuns []pipeline.Run
	for _, run := range slices.SortedFunc(slices.Values(p.Runs), pipeline.Run.CompareCreation) {
		if run.Manual() {
			manualRuns = append(manualRuns, run)
			continue
		}
		commitRuns = append(commitRuns, run)
	}

	var graph Graph
	top := graph.placeBand(nil, commitRuns, margin) + bandGap
	for _, run := range manualRuns {
		top = graph.placeBand(&run, []pipeline.Run{run}, top) + bandGap
	}

	for _, start := range graph.StartPoints {
		graph.Width = max(graph.Width, start.X+start.Width+margin)
		graph.Height = max(graph.Height, start.Y+start.Height+margin)
	}
	for _, box := range graph.RunBoxes {
		graph.Width = max(graph.Width, box.X+box.Width+margin)
		graph.Height = max(graph.Height, box.Y+box.Height+margin)
	}
	return graph
}

func (g *Graph) placeBand(manual *pipeline.Run, firstColumnRuns []pipeline.Run, top int) int {
	type waiting struct {
		run      pipeline.Run
		upstream *RunBox
	}

	var column []waiting
	for _, run := range firstColumnRuns {
		column = append(column, waiting{run: run})
	}
	var firstColumn []RunBox
	x, bottom := margin+startPointWidth+runGapX, top
	for len(column) > 0 {
		var nextColumn []waiting
		y, columnWidth := top, 0
		for _, each := range column {
			if each.upstream != nil {
				y = max(y, each.upstream.Y)
			}
			box := newRunBox(each.run, x, y)
			g.RunBoxes = append(g.RunBoxes, box)
			if each.upstream == nil {
				firstColumn = append(firstColumn, box)
			} else {
				g.Lines = append(g.Lines, Line{FromX: each.upstream.X + each.upstream.Width, FromY: each.upstream.Y + runHeadMiddle, ToX: box.X, ToY: box.Y + runHeadMiddle, Dashed: true})
			}
			for _, downstream := range slices.SortedFunc(slices.Values(each.run.Downstream), pipeline.Run.CompareCreation) {
				nextColumn = append(nextColumn, waiting{run: downstream, upstream: &box})
			}
			y = box.Y + box.Height + runGapY
			bottom = max(bottom, box.Y+box.Height)
			columnWidth = max(columnWidth, box.Width)
		}
		x += columnWidth + runGapX
		column = nextColumn
	}

	start := StartPoint{X: margin, Y: top, Width: startPointWidth, Height: startPointHeight, Run: manual}
	if len(firstColumn) > 0 {
		first, last := firstColumn[0], firstColumn[len(firstColumn)-1]
		start.Y = max(top, (first.Y+last.Y+last.Height)/2-start.Height/2)
	}
	g.StartPoints = append(g.StartPoints, start)
	for _, box := range firstColumn {
		g.Lines = append(g.Lines, Line{FromX: start.X + start.Width, FromY: start.Y + start.Height/2, ToX: box.X, ToY: box.Y + runHeadMiddle})
	}
	return max(bottom, start.Y+start.Height)
}
