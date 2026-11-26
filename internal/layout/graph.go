package layout

import "github.com/hpcsc/gh-pipeline/internal/pipeline"

const (
	margin           = 24
	startPointWidth  = 180
	startPointHeight = 104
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
	FromX int
	FromY int
	ToX   int
	ToY   int
}

type Graph struct {
	Width       int
	Height      int
	StartPoints []StartPoint
	RunBoxes    []RunBox
	Lines       []Line
}

func Place(p pipeline.Pipeline) Graph {
	runX := margin + startPointWidth + runGapX
	y := margin
	var runs []RunBox
	for _, run := range p.RunsAtEveryDepth() {
		box := newRunBox(run, runX, y)
		runs = append(runs, box)
		y = box.Y + box.Height + runGapY
	}

	start := StartPoint{X: margin, Y: margin, Width: startPointWidth, Height: startPointHeight}
	if len(runs) > 0 {
		last := runs[len(runs)-1]
		middle := (runs[0].Y + last.Y + last.Height) / 2
		start.Y = max(margin, middle-startPointHeight/2)
	}

	graph := Graph{
		Width:       start.X + start.Width + margin,
		Height:      start.Y + start.Height + margin,
		StartPoints: []StartPoint{start},
		RunBoxes:    runs,
	}
	for _, box := range runs {
		graph.Lines = append(graph.Lines, Line{
			FromX: start.X + start.Width,
			FromY: start.Y + start.Height/2,
			ToX:   box.X,
			ToY:   box.Y + runHeadMiddle,
		})
		graph.Width = max(graph.Width, box.X+box.Width+margin)
		graph.Height = max(graph.Height, box.Y+box.Height+margin)
	}
	return graph
}
