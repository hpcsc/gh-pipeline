package view

import (
	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type runDetails struct {
	Name             string
	State            shownState
	Address          string
	Event            string
	Actor            string
	Upstream         *shownUpstream
	UpstreamWaitTime string
	Marks            []string
	ConcurrencyGroup *shownConcurrencyGroup
}

func newRunDetails(run pipeline.Run, p pipeline.Pipeline, selection selection, finder holderFinder) runDetails {
	details := runDetails{
		Name:    run.WorkflowName,
		State:   shownStates[run.State()],
		Address: run.URL,
		Event:   run.Event,
		Actor:   run.Actor,
		Marks:   text.UpstreamMarks(run),
	}
	if upstream, found := p.UpstreamOf(run); found {
		shown := newShownUpstream(upstream, selection)
		details.Upstream = &shown
		if wait, waited := run.UpstreamWaitTime(upstream); waited {
			details.UpstreamWaitTime = text.Duration(wait)
		}
	}
	if run.WaitsForConcurrencyGroup() {
		group := finder.shownGroupOfRun(run)
		details.ConcurrencyGroup = &group
	}
	return details
}

type shownUpstream struct {
	Name           string
	ID             int64
	Attempt        int
	State          shownState
	EndedAt        *shownTime
	DetailsAddress string
}

func newShownUpstream(upstream pipeline.Run, selection selection) shownUpstream {
	shown := shownUpstream{
		Name:           upstream.WorkflowName,
		ID:             upstream.ID,
		Attempt:        upstream.Attempt,
		State:          shownStates[upstream.State()],
		DetailsAddress: selection.runDetailsAddressOf(upstream),
	}
	if upstream.State().Completed() {
		endedAt := newShownTime(upstream.EndedAt)
		shown.EndedAt = &endedAt
	}
	return shown
}
