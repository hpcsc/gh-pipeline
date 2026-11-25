package pipeline

import (
	"cmp"
	"slices"
)

type Pipeline struct {
	Commit     Commit
	Runs       []Run
	PushedWith *Commit
}

func New(commit Commit, runs []Run, pushedWith *Commit) Pipeline {
	inCreationOrder := slices.Clone(runs)
	slices.SortFunc(inCreationOrder, func(a, b Run) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})

	return Pipeline{Commit: commit, Runs: inCreationOrder, PushedWith: pushedWith}
}
