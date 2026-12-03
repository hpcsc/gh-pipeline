package view

import (
	"strconv"
	"strings"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type detailsAddresses struct {
	commitAddress string
	query         string
}

func (d detailsAddresses) runDetailsAddressOf(run pipeline.Run) string {
	return d.addressBelowCommit(d.belowCommitOfRun(strconv.FormatInt(run.ID, 10)))
}

func (d detailsAddresses) jobBoxDetailsAddressOf(job pipeline.Job) string {
	return d.addressBelowCommit(d.belowCommitOfJob(strconv.FormatInt(job.ID, 10)))
}

func (d detailsAddresses) addressBelowCommit(below []string) string {
	return d.commitAddress + "/" + strings.Join(below, "/") + d.query
}

func (d detailsAddresses) belowCommitOfRun(runID string) []string {
	return []string{"runs", runID}
}

func (d detailsAddresses) belowCommitOfJob(jobID string) []string {
	return []string{"jobs", jobID}
}
