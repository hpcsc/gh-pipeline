package view

import (
	"slices"
	"strconv"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type selection struct {
	addresses detailsAddresses
	runID     string
	jobID     string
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
		return s.addresses.belowCommitOfRun(s.runID)
	case s.namesJob():
		return s.addresses.belowCommitOfJob(s.jobID)
	default:
		return nil
	}
}

func (s selection) runDetailsAddressOf(run pipeline.Run) string {
	return s.addresses.runDetailsAddressOf(run)
}

func (s selection) jobBoxDetailsAddressOf(job pipeline.Job) string {
	return s.addresses.jobBoxDetailsAddressOf(job)
}
