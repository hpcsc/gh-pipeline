package view

import (
	"fmt"
	"strconv"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/layout"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type shownTimeline struct {
	Start   shownTime
	Ticks   []shownTick
	RunBars []shownRunBar
}

func newShownTimeline(p pipeline.Pipeline, now time.Time) shownTimeline {
	timeline := layout.PlaceOnTimeline(p, now)
	shown := shownTimeline{Start: newShownTime(timeline.Start)}
	for _, tick := range timeline.Ticks {
		if tick.After > 0 {
			shown.Ticks = append(shown.Ticks, newShownTick(tick))
		}
	}
	for _, bar := range timeline.RunBars {
		shown.RunBars = append(shown.RunBars, newShownRunBar(bar, now))
	}
	return shown
}

type shownTick struct {
	Text string
	Left string
}

func newShownTick(tick layout.Tick) shownTick {
	return shownTick{Text: fmt.Sprintf("+%dm", int(tick.After.Minutes())), Left: percentOf(tick.Share)}
}

type shownRunBar struct {
	Name    string
	State   shownState
	RunPart *shownBarPart
	RunTime shownDuration
	JobBars []shownJobBar
}

func newShownRunBar(bar layout.RunBar, now time.Time) shownRunBar {
	runTime, _ := bar.Run.RunTime(now)
	shown := shownRunBar{
		Name:    bar.Run.WorkflowName,
		State:   shownStates[bar.Run.State()],
		RunPart: newShownBarPart(bar.RunPart, "run time "+text.Duration(runTime)),
		RunTime: newShownRunTime(bar.Run, now),
	}
	for _, jobBar := range bar.JobBars {
		shown.JobBars = append(shown.JobBars, newShownJobBar(jobBar, bar.Run, now))
	}
	return shown
}

type shownJobBar struct {
	Name         string
	State        shownState
	ApprovalPart *shownBarPart
	WaitPart     *shownBarPart
	RunPart      *shownBarPart
	ReachedChip  *shownReachedChip
	RunTime      shownDuration
}

func newShownJobBar(bar layout.JobBar, run pipeline.Run, now time.Time) shownJobBar {
	approvalWait, _ := run.ApprovalWaitTimeOf(bar.Job, now)
	runnerWait, _ := run.RunnerWaitTimeOf(bar.Job, now)
	runTime, _ := bar.Job.RunTime(now)
	return shownJobBar{
		Name:         bar.Job.Name,
		State:        newShownJobState(bar.Job),
		ApprovalPart: newShownBarPart(bar.ApprovalPart, "waited "+text.Duration(approvalWait)+" for approval"),
		WaitPart:     newShownBarPart(bar.WaitPart, "waited "+text.Duration(runnerWait)+" for a runner"),
		RunPart:      newShownBarPart(bar.RunPart, "run time "+text.Duration(runTime)),
		ReachedChip:  newShownReachedChip(bar),
		RunTime:      newShownJobRunTime(bar.Job, run, now),
	}
}

type shownReachedChip struct {
	Text      string
	Left      string
	MaxWidth  string
	BeforeEnd bool
}

func newShownReachedChip(bar layout.JobBar) *shownReachedChip {
	environment, reached := bar.Job.Reached()
	if !reached || bar.RunPart == nil {
		return nil
	}
	end := bar.RunPart.To
	return &shownReachedChip{Text: environment.NameWithMatrixValues() + " live", Left: percentOf(end), MaxWidth: percentOf(max(end, 1-end)), BeforeEnd: end > 0.5}
}

type shownBarPart struct {
	Left  string
	Width string
	Title string
}

func newShownBarPart(part *layout.BarPart, title string) *shownBarPart {
	if part == nil {
		return nil
	}
	return &shownBarPart{Left: percentOf(part.From), Width: percentOf(part.To - part.From), Title: title}
}

func percentOf(share float64) string {
	return strconv.FormatFloat(share*100, 'f', 2, 64)
}
