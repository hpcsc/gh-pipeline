package server

import (
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type runDetails struct {
	Name    string
	State   shownState
	Address string
}

func newRunDetails(run pipeline.Run) runDetails {
	return runDetails{Name: run.WorkflowName, State: shownStates[run.State()], Address: run.URL}
}
