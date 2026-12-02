package view

import "github.com/hpcsc/gh-pipeline/internal/github"

type shownReadProblem struct {
	DataFrom      shownTime
	BeforeStart   bool
	StartsAgainAt *shownTime
}

func newShownReadProblem(readProblem func() (github.ReadProblem, bool)) *shownReadProblem {
	if readProblem == nil {
		return nil
	}
	problem, found := readProblem()
	if !found {
		return nil
	}
	shown := &shownReadProblem{DataFrom: newShownTime(problem.LastSuccessAt)}
	if problem.LastSuccessAt.IsZero() {
		shown = &shownReadProblem{DataFrom: newShownTime(problem.BoardStartedAt), BeforeStart: true}
	}
	if problem.Refusal != nil {
		startsAgainAt := newShownTime(problem.Refusal.Until)
		shown.StartsAgainAt = &startsAgainAt
	}
	return shown
}
