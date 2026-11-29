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
	jobMiddle        = jobHeight / 2
	jobGap           = 10
	jobColumnGap     = 70
	jobPadding       = 10
	iconTop          = 28
	iconSize         = 14
	iconStep         = iconSize + 2
	iconsPerRow      = (jobWidth - 2*jobPadding + iconStep - iconSize) / iconStep
)

type StartPoint struct {
	X      int
	Y      int
	Width  int
	Height int
	Run    *pipeline.Run
}

type Icon struct {
	Job    pipeline.Job
	X      int
	Y      int
	Width  int
	Height int
}

type JobBox struct {
	Jobs    []pipeline.Job
	YAMLJob *pipeline.YAMLJob
	X       int
	Y       int
	Width   int
	Height  int
	Icons   []Icon
}

func (b *JobBox) place(x, y int) {
	b.X, b.Y, b.Width, b.Height = x, y, jobWidth, jobHeight
	if len(b.Jobs) == 1 {
		return
	}
	for i, job := range b.Jobs {
		b.Icons = append(b.Icons, Icon{
			Job:    job,
			X:      x + jobPadding + i%iconsPerRow*iconStep,
			Y:      y + iconTop + i/iconsPerRow*iconStep,
			Width:  iconSize,
			Height: iconSize,
		})
	}
	b.Height += (len(b.Jobs) - 1) / iconsPerRow * iconStep
}

func (b JobBox) needs() []string {
	if b.YAMLJob == nil {
		return nil
	}
	return b.YAMLJob.Needs
}

type RunLink struct {
	Upstream *pipeline.Run
	Run      pipeline.Run
}

type Line struct {
	FromX   int
	FromY   int
	ToX     int
	ToY     int
	Dashed  bool
	LabelX  int
	LabelY  int
	RunLink *RunLink
}

func newLine(fromX, fromY, toX, toY, gapBeforeTo int) Line {
	labelX := toX - gapBeforeTo/2
	labelY := toY
	if fromX < labelX {
		labelY = fromY + (toY-fromY)*(labelX-fromX)/(toX-fromX)
	}
	return Line{FromX: fromX, FromY: fromY, ToX: toX, ToY: toY, LabelX: labelX, LabelY: labelY}
}

type RunBox struct {
	Run      pipeline.Run
	X        int
	Y        int
	Width    int
	Height   int
	JobBoxes []JobBox
	Lines    []Line
}

func newRunBox(run pipeline.Run, x, y int) RunBox {
	box := RunBox{Run: run, X: x, Y: y}
	jobBoxOfKey := map[string]int{}
	for _, job := range run.Jobs {
		if job.YAMLJob != nil {
			if i, found := jobBoxOfKey[job.YAMLJob.Key]; found {
				box.JobBoxes[i].Jobs = append(box.JobBoxes[i].Jobs, job)
				continue
			}
			jobBoxOfKey[job.YAMLJob.Key] = len(box.JobBoxes)
		}
		box.JobBoxes = append(box.JobBoxes, JobBox{Jobs: []pipeline.Job{job}, YAMLJob: job.YAMLJob})
	}

	columnOfJobBox := map[int]int{}
	var columnBottoms []int
	for i := range box.JobBoxes {
		column := box.columnOf(i, jobBoxOfKey, columnOfJobBox)
		for len(columnBottoms) <= column {
			columnBottoms = append(columnBottoms, y+runHead)
		}
		box.JobBoxes[i].place(x+runPadding+column*(jobWidth+jobColumnGap), columnBottoms[column])
		columnBottoms[column] = box.JobBoxes[i].Y + box.JobBoxes[i].Height + jobGap
	}

	for _, to := range box.JobBoxes {
		for _, need := range to.needs() {
			if i, found := jobBoxOfKey[need]; found {
				from := box.JobBoxes[i]
				box.Lines = append(box.Lines, newLine(from.X+from.Width, from.Y+jobMiddle, to.X, to.Y+jobMiddle, jobColumnGap))
			}
		}
	}

	bottom := y + runHead
	for _, columnBottom := range columnBottoms {
		bottom = max(bottom, columnBottom)
	}
	columns := max(1, len(columnBottoms))
	box.Width = runPadding + columns*jobWidth + (columns-1)*jobColumnGap + runPadding
	box.Height = bottom - jobGap + runPadding - y
	return box
}

func (b RunBox) columnOf(i int, jobBoxOfKey map[string]int, columnOfJobBox map[int]int) int {
	if column, known := columnOfJobBox[i]; known {
		return column
	}
	columnOfJobBox[i] = 0
	column := 0
	for _, need := range b.JobBoxes[i].needs() {
		if needed, found := jobBoxOfKey[need]; found {
			column = max(column, b.columnOf(needed, jobBoxOfKey, columnOfJobBox)+1)
		}
	}
	columnOfJobBox[i] = column
	return column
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
				line := newLine(each.upstream.X+each.upstream.Width, each.upstream.Y+runHeadMiddle, box.X, box.Y+runHeadMiddle, runGapX)
				line.Dashed = each.run.Rule != pipeline.NamedInRunName
				line.RunLink = &RunLink{Upstream: &each.upstream.Run, Run: box.Run}
				g.Lines = append(g.Lines, line)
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
		line := newLine(start.X+start.Width, start.Y+start.Height/2, box.X, box.Y+runHeadMiddle, runGapX)
		line.RunLink = &RunLink{Run: box.Run}
		g.Lines = append(g.Lines, line)
	}
	return max(bottom, start.Y+start.Height)
}
