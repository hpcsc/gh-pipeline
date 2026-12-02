package view

import (
	"slices"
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
	Approvals         []shownApproval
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
	var approvals []pipeline.Approval
	jobsOfEnvironment := map[string][]pipeline.Job{}
	for _, job := range box.Jobs {
		details.Rows = append(details.Rows, newJobRow(job, run, now))
		approval, found := run.ApprovalOf(job)
		if !found {
			continue
		}
		if _, seen := jobsOfEnvironment[approval.EnvironmentKey()]; !seen {
			approvals = append(approvals, approval)
		}
		jobsOfEnvironment[approval.EnvironmentKey()] = append(jobsOfEnvironment[approval.EnvironmentKey()], job)
	}
	for _, approval := range approvals {
		details.Approvals = append(details.Approvals, newShownApproval(approval, jobsOfEnvironment[approval.EnvironmentKey()], run))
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

type shownReview struct {
	Approved   bool
	ReviewedBy string
	ReviewedAt *shownTime
	Comment    string
}

type shownApproval struct {
	Environment       string
	Address           string
	Waits             bool
	People            []string
	Teams             []string
	Review            *shownReview
	EndedWithNoReview bool
}

func newShownApproval(approval pipeline.Approval, jobs []pipeline.Job, run pipeline.Run) shownApproval {
	shown := shownApproval{Environment: approval.Environment, Address: run.URL}
	switch {
	case slices.ContainsFunc(jobs, pipeline.Job.WaitsForApproval):
		shown.Waits = true
		for _, reviewer := range approval.Reviewers {
			if reviewer.Team {
				shown.Teams = append(shown.Teams, reviewer.Name)
				continue
			}
			shown.People = append(shown.People, reviewer.Name)
		}
	case approval.Review != nil:
		review := shownReview{Approved: approval.Review.Approved, ReviewedBy: approval.Review.ReviewedBy, Comment: approval.Review.Comment}
		if !approval.Review.ReviewedAt.IsZero() {
			at := newShownTime(approval.Review.ReviewedAt)
			review.ReviewedAt = &at
		}
		shown.Review = &review
	default:
		shown.EndedWithNoReview = true
	}
	return shown
}
