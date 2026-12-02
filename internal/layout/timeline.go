package layout

import (
	"time"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

const (
	shortestAxis        = time.Minute
	mostTicksAfterStart = 10
)

var shortSteps = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute, 60 * time.Minute, 120 * time.Minute}

type BarPart struct {
	From float64
	To   float64
}

type Tick struct {
	After time.Duration
	Share float64
}

type JobBar struct {
	Job          pipeline.Job
	ApprovalPart *BarPart
	WaitPart     *BarPart
	RunPart      *BarPart
}

type RunBar struct {
	Run     pipeline.Run
	RunPart *BarPart
	JobBars []JobBar
}

type Timeline struct {
	Start   time.Time
	length  time.Duration
	Ticks   []Tick
	RunBars []RunBar
}

func PlaceOnTimeline(p pipeline.Pipeline, now time.Time) Timeline {
	duration, ok := p.Duration(now)
	if !ok {
		return Timeline{}
	}
	runs := p.RunsAtEveryDepth()
	timeline := Timeline{Start: runs[0].CreatedAt, length: max(duration, shortestAxis)}
	timeline.Ticks = timeline.ticks()
	for _, run := range runs {
		timeline.RunBars = append(timeline.RunBars, timeline.runBarOf(run, now))
	}
	return timeline
}

func (t Timeline) ticks() []Tick {
	step := t.tickStep()
	var ticks []Tick
	for i := range t.length/step + 1 {
		after := i * step
		ticks = append(ticks, Tick{After: after, Share: t.shareOf(t.Start.Add(after))})
	}
	return ticks
}

func (t Timeline) tickStep() time.Duration {
	for _, step := range shortSteps {
		if t.length/step <= mostTicksAfterStart {
			return step
		}
	}
	longStepUnit := shortSteps[len(shortSteps)-1]
	return (t.length/((mostTicksAfterStart+1)*longStepUnit) + 1) * longStepUnit
}

func (t Timeline) runBarOf(run pipeline.Run, now time.Time) RunBar {
	bar := RunBar{Run: run}
	if runTime, ok := run.RunTime(now); ok {
		bar.RunPart = t.partOf(run.StartedAt, run.StartedAt.Add(runTime))
	}
	for _, job := range run.Jobs {
		bar.JobBars = append(bar.JobBars, t.jobBarOf(job, run, now))
	}
	return bar
}

func (t Timeline) jobBarOf(job pipeline.Job, run pipeline.Run, now time.Time) JobBar {
	bar := JobBar{Job: job}
	waitStart := job.CreatedAt
	wait, _ := job.WaitTime(now)
	if approval, found := run.ApprovalOf(job); found {
		if approvalWait, waited := job.ApprovalWaitTime(approval, now); waited {
			waitStart = job.CreatedAt.Add(approvalWait)
			bar.ApprovalPart = t.partOf(job.CreatedAt, waitStart)
			if job.EndedWithNoApproval(approval) {
				return bar
			}
		}
		wait, _ = job.RunnerWaitTime(approval, now)
	}
	if wait > 0 {
		bar.WaitPart = t.partOf(waitStart, waitStart.Add(wait))
	}
	if runTime, ok := job.RunTime(now); ok && !job.Skipped() {
		bar.RunPart = t.partOf(job.StartedAt, job.StartedAt.Add(runTime))
	}
	return bar
}

func (t Timeline) partOf(from, to time.Time) *BarPart {
	part := BarPart{From: t.shareOf(from)}
	part.To = max(part.From, t.shareOf(to))
	return &part
}

func (t Timeline) shareOf(at time.Time) float64 {
	return min(max(float64(at.Sub(t.Start))/float64(t.length), 0), 1)
}
