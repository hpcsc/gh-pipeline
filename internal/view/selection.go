package view

import (
	"slices"
	"strconv"
	"strings"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type selection struct {
	commitAddress string
	query         string
	runID         string
	jobID         string
}

func (s selection) ofCommit(commitAddress string) selection {
	return selection{commitAddress: commitAddress, query: s.query}
}

func (s selection) namesRun() bool {
	return s.runID != ""
}

func (s selection) namesJob() bool {
	return s.jobID != ""
}

func (s selection) selects(run pipeline.Run) bool {
	return s.runID == strconv.FormatInt(run.ID, 10)
}

func (s selection) selectsBoxOf(jobs []pipeline.Job) bool {
	return slices.ContainsFunc(jobs, func(job pipeline.Job) bool { return s.jobID == strconv.FormatInt(job.ID, 10) })
}

func (s selection) belowCommit() []string {
	switch {
	case s.namesRun():
		return s.belowCommitOfRun(s.runID)
	case s.namesJob():
		return s.belowCommitOfJob(s.jobID)
	default:
		return nil
	}
}

func (s selection) runDetailsAddressOf(run pipeline.Run) string {
	return s.addressBelowCommit(s.belowCommitOfRun(strconv.FormatInt(run.ID, 10)))
}

func (s selection) jobBoxDetailsAddressOf(job pipeline.Job) string {
	return s.addressBelowCommit(s.belowCommitOfJob(strconv.FormatInt(job.ID, 10)))
}

func (s selection) addressBelowCommit(below []string) string {
	return s.commitAddress + "/" + strings.Join(below, "/") + s.query
}

func (s selection) belowCommitOfRun(runID string) []string {
	return []string{"runs", runID}
}

func (s selection) belowCommitOfJob(jobID string) []string {
	return []string{"jobs", jobID}
}
