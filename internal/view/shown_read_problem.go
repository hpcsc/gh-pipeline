package view

import "github.com/hpcsc/gh-pipeline/internal/github"

type shownReadProblem struct {
	DataFrom    shownTime
	BeforeStart bool
}

func newShownReadProblem(readProblem func() (github.ReadProblem, bool)) *shownReadProblem {
	if readProblem == nil {
		return nil
	}
	problem, found := readProblem()
	if !found {
		return nil
	}
	if problem.LastSuccessAt.IsZero() {
		return &shownReadProblem{DataFrom: newShownTime(problem.BoardStartedAt), BeforeStart: true}
	}
	return &shownReadProblem{DataFrom: newShownTime(problem.LastSuccessAt)}
}
