package server

import (
	"strconv"
	"strings"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type selection struct {
	commitAddress string
	query         string
	runID         string
}

func (s selection) namesRun() bool {
	return s.runID != ""
}

func (s selection) selects(run pipeline.Run) bool {
	return s.runID == strconv.FormatInt(run.ID, 10)
}

func (s selection) belowCommit() []string {
	if !s.namesRun() {
		return nil
	}
	return s.belowCommitOfRun(s.runID)
}

func (s selection) runDetailsAddressOf(run pipeline.Run) string {
	return s.commitAddress + "/" + strings.Join(s.belowCommitOfRun(strconv.FormatInt(run.ID, 10)), "/") + s.query
}

func (s selection) belowCommitOfRun(runID string) []string {
	return []string{"runs", runID}
}
