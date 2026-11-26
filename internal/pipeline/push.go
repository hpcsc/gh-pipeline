package pipeline

import (
	"slices"
	"time"
)

var pullRequestEvents = []string{"pull_request", "pull_request_target"}

type Push struct {
	Newest Commit
	Older  []Commit
}

func Pushes(commits []Commit, runs map[string][]Run, oldestRunKept time.Time) []Push {
	commits = slices.Clone(commits)
	slices.SortStableFunc(commits, func(a, b Commit) int { return b.CommittedAt.Compare(a.CommittedAt) })

	positions := map[string]int{}
	isParent := map[string]bool{}
	for i, commit := range commits {
		positions[commit.SHA] = i
		for _, parent := range commit.Parents {
			isParent[parent] = true
		}
	}

	onFirstParentChain := make([]bool, len(commits))
	at := slices.IndexFunc(commits, func(commit Commit) bool { return !isParent[commit.SHA] })
	for at >= 0 {
		onFirstParentChain[at] = true
		if len(commits[at].Parents) == 0 {
			break
		}
		next, given := positions[commits[at].Parents[0]]
		if !given {
			break
		}
		at = next
	}

	newest := make([]bool, len(commits))
	for i, commit := range commits {
		commitRuns := runs[commit.SHA]
		hasBranchRun := slices.ContainsFunc(commitRuns, func(run Run) bool {
			return !slices.Contains(pullRequestEvents, run.Event)
		})
		runsCanHaveBeenDeleted := len(commitRuns) == 0 && commit.CommittedAt.Before(oldestRunKept)
		newest[i] = onFirstParentChain[i] && (hasBranchRun || runsCanHaveBeenDeleted)
	}

	newestOf := map[int]int{}
	walkFrom := func(newestCommit int) {
		toWalk := []int{newestCommit}
		for len(toWalk) > 0 {
			walked := toWalk[len(toWalk)-1]
			toWalk = toWalk[:len(toWalk)-1]
			for _, parent := range commits[walked].Parents {
				i, given := positions[parent]
				if _, older := newestOf[i]; !given || newest[i] || older {
					continue
				}
				newestOf[i] = newestCommit
				toWalk = append(toWalk, i)
			}
		}
	}
	for i := range slices.Backward(commits) {
		if newest[i] {
			walkFrom(i)
		}
	}
	for i := range slices.Backward(commits) {
		if _, older := newestOf[i]; onFirstParentChain[i] && !older {
			newest[i] = true
			walkFrom(i)
		}
	}

	var pushes []Push
	pushOf := map[int]int{}
	for i, commit := range commits {
		if _, older := newestOf[i]; !older {
			pushOf[i] = len(pushes)
			pushes = append(pushes, Push{Newest: commit})
		}
	}
	for i, commit := range commits {
		if newestCommit, older := newestOf[i]; older {
			pushes[pushOf[newestCommit]].Older = append(pushes[pushOf[newestCommit]].Older, commit)
		}
	}
	return pushes
}

func (p Push) Holds(sha string) bool {
	return p.Newest.SHA == sha || slices.ContainsFunc(p.Older, func(commit Commit) bool { return commit.SHA == sha })
}
