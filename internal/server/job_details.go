package server

import (
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/layout"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type jobBoxDetails struct {
	Name              string
	State             shownState
	WorkflowName      string
	RunDetailsAddress string
	YAMLKey           string
	Needs             []string
	MoreNeeds         int
	Rows              []jobRow
}

func newJobBoxDetails(box layout.JobBox, run pipeline.Run, selection selection, now time.Time) jobBoxDetails {
	shownBox := newShownJobBox(box, run, selection, now)
	details := jobBoxDetails{
		Name:              shownBox.Name,
		State:             shownBox.State,
		WorkflowName:      run.WorkflowName,
		RunDetailsAddress: selection.runDetailsAddressOf(run),
	}
	if box.YAMLJob != nil {
		details.YAMLKey = box.YAMLJob.Key
		details.Needs, details.MoreNeeds = needsShownOf(box.YAMLJob)
	}
	for _, job := range box.Jobs {
		details.Rows = append(details.Rows, newJobRow(job, run, now))
	}
	return details
}

type jobRow struct {
	Name         string
	State        shownState
	MatrixValues string
	Environment  string
	StartedAt    *shownTime
	WaitTime     *shownDuration
	RunTime      shownDuration
	Address      string
}

func newJobRow(job pipeline.Job, run pipeline.Run, now time.Time) jobRow {
	row := jobRow{
		Name:         job.Name,
		State:        shownStates[job.State()],
		MatrixValues: job.MatrixValues,
		Environment:  job.Environment,
		RunTime:      newShownJobRunTime(job, now),
		Address:      run.JobURL(job),
	}
	if _, started := job.RunTime(now); started && !job.Skipped() && !job.StartedAt.IsZero() {
		startedAt := newShownTime(job.StartedAt)
		row.StartedAt = &startedAt
	}
	if wait, waited := job.WaitTime(now); waited {
		waitTime := newShownDuration(text.Duration(wait), wait, job.State() == pipeline.Queued)
		row.WaitTime = &waitTime
	}
	return row
}
