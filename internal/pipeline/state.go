package pipeline

import "slices"

type State string

const (
	Queued     State = "queued"
	InProgress State = "in_progress"
	Success    State = "success"
	Failure    State = "failure"
	Cancelled  State = "cancelled"
	Skipped    State = "skipped"
)

func newState(conclusion string, started bool) State {
	switch {
	case conclusion == "" && started:
		return InProgress
	case conclusion == "":
		return Queued
	}

	switch conclusion {
	case "success":
		return Success
	case "skipped", "neutral":
		return Skipped
	case "cancelled":
		return Cancelled
	default:
		return Failure
	}
}

func (s State) Completed() bool {
	return s != Queued && s != InProgress
}

func resultOf(completed []State) State {
	switch {
	case slices.Contains(completed, Failure):
		return Failure
	case slices.Contains(completed, Cancelled):
		return Cancelled
	case !slices.ContainsFunc(completed, func(state State) bool { return state != Skipped }):
		return Skipped
	default:
		return Success
	}
}
