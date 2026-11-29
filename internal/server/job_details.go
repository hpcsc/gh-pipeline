package server

import (
	"time"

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
	return details
}
