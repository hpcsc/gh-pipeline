package view

import (
	"slices"
	"strconv"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/layout"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type jobBoxDetails struct {
	Name                  string
	State                 shownState
	WorkflowName          string
	RunDetailsAddress     string
	YAMLKey               string
	Needs                 []string
	MoreNeeds             int
	ConcurrencyGroup      *shownConcurrencyGroup
	Rows                  []jobRow
	Approvals             []shownApproval
	FailedOrCancelledJobs []shownFailedOrCancelledJob
}

func newJobBoxDetails(box layout.JobBox, run pipeline.Run, selection selection, finder groupRunFinder, now time.Time) jobBoxDetails {
	shownBox := newShownJobBox(box, run, selection, finder, now)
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
	if waiting := slices.IndexFunc(box.Jobs, pipeline.Job.WaitsForConcurrencyGroup); waiting >= 0 {
		group := finder.shownWaitOfJob(box.Jobs[waiting], run)
		details.ConcurrencyGroup = &group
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
		details.Approvals = append(details.Approvals, newShownApproval(approval, jobsOfEnvironment[approval.EnvironmentKey()], run, now))
	}
	for _, job := range box.Jobs {
		if failedOrCancelledJob, failedOrCancelled := newShownFailedOrCancelledJob(job, run); failedOrCancelled {
			details.FailedOrCancelledJobs = append(details.FailedOrCancelledJobs, failedOrCancelledJob)
		}
	}
	return details
}

type jobRow struct {
	Name           string
	State          shownState
	MatrixValues   string
	Environment    string
	StartedAt      *shownTime
	RunnerWaitTime *shownDuration
	RunTime        shownDuration
	Address        string
}

func newJobRow(job pipeline.Job, run pipeline.Run, now time.Time) jobRow {
	row := jobRow{
		Name:         job.Name,
		State:        newShownJobState(job),
		MatrixValues: job.MatrixValues,
		Environment:  job.Environment,
		RunTime:      newShownJobRunTime(job, run, now),
		Address:      run.JobURL(job),
	}
	if _, started := job.RunTime(now); started && !job.Skipped() && !job.StartedAt.IsZero() {
		startedAt := newShownTime(job.StartedAt)
		row.StartedAt = &startedAt
	}
	if wait, waited := run.RunnerWaitTimeOf(job, now); waited {
		waitTime := newShownDuration(text.Duration(wait), wait, job.State() == pipeline.Queued)
		row.RunnerWaitTime = &waitTime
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
	ApprovalWaitTime  *shownDuration
}

func newShownApproval(approval pipeline.Approval, jobs []pipeline.Job, run pipeline.Run, now time.Time) shownApproval {
	shown := shownApproval{Environment: approval.Environment, Address: run.URL, ApprovalWaitTime: newShownApprovalWaitTime(jobs, run, now)}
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

func newShownApprovalWaitTime(jobs []pipeline.Job, run pipeline.Run, now time.Time) *shownDuration {
	if waiting := slices.IndexFunc(jobs, pipeline.Job.WaitsForApproval); waiting >= 0 {
		jobs = jobs[waiting : waiting+1]
	}
	for _, job := range jobs {
		if wait, waited := run.ApprovalWaitTimeOf(job, now); waited {
			waitTime := newShownDuration(text.Duration(wait), wait, job.WaitsForApproval())
			return &waitTime
		}
	}
	return nil
}

type shownStep struct {
	Number  int
	Name    string
	Address string
}

type shownAnnotation struct {
	Message     string
	PathAndLine string
	Address     string
}

func newShownAnnotation(annotation pipeline.Annotation) shownAnnotation {
	shown := shownAnnotation{Message: annotation.Message, Address: annotation.URL}
	if annotation.Path != "" {
		shown.PathAndLine = annotation.Path + ":" + strconv.Itoa(annotation.Line)
	}
	return shown
}

type shownFailedOrCancelledJob struct {
	Name            string
	Cancelled       bool
	BeforeFirstStep bool
	Step            *shownStep
	AnnotationsRead bool
	Annotations     []shownAnnotation
	MoreAnnotations int
}

func newShownFailedOrCancelledJob(job pipeline.Job, run pipeline.Run) (shownFailedOrCancelledJob, bool) {
	shown := shownFailedOrCancelledJob{Name: job.Name}
	switch {
	case job.State() == pipeline.Cancelled:
		shown.Cancelled = true
		return shown, true
	case job.State() != pipeline.Failure:
		return shownFailedOrCancelledJob{}, false
	case job.FailedStep != (pipeline.Step{}):
		shown.Step = &shownStep{Number: job.FailedStep.Number, Name: job.FailedStep.Name, Address: run.StepURL(job, job.FailedStep)}
	default:
		shown.BeforeFirstStep = job.FailedBeforeFirstStep()
	}
	annotations, read := run.AnnotationsOf(job)
	shown.AnnotationsRead = read
	shown.MoreAnnotations = annotations.More
	for _, annotation := range annotations.Annotations {
		shown.Annotations = append(shown.Annotations, newShownAnnotation(annotation))
	}
	return shown, true
}
