//go:build unit

package pipeline_test

import (
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestPush(t *testing.T) {
	morning := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	keptSinceAugust := time.Date(2026, 8, 22, 9, 0, 0, 0, time.UTC)
	pushRun := pipeline.Run{ID: 30433642, WorkflowName: "CI", Event: "push"}
	pullRequestRun := pipeline.Run{ID: 30433700, WorkflowName: "CI", Event: "pull_request"}

	t.Run("pushes", func(t *testing.T) {
		for _, event := range []string{"push", "schedule", "workflow_dispatch", "workflow_run", "dynamic"} {
			t.Run("a commit with a run of "+event+" is the newest commit of a push, with the older commits that it has as ancestors", func(t *testing.T) {
				addRetry := commitAt("add-retry", morning, "outside")
				logRetry := commitAt("log-retry", morning.Add(10*time.Minute), "add-retry")

				pushes := pipeline.Pushes([]pipeline.Commit{logRetry, addRetry}, map[string][]pipeline.Run{
					"log-retry": {{ID: 30433650, WorkflowName: "CI", Event: event}},
				}, keptSinceAugust)

				require.Equal(t, []pipeline.Push{{Newest: logRetry, Older: []pipeline.Commit{addRetry}}}, pushes)
			})
		}

		for _, event := range []string{"pull_request", "pull_request_target"} {
			t.Run("a commit whose only runs are of "+event+" takes none of its ancestors into its push, so each commit is a push of its own", func(t *testing.T) {
				addRetry := commitAt("add-retry", morning, "outside")
				logRetry := commitAt("log-retry", morning.Add(10*time.Minute), "add-retry")

				pushes := pipeline.Pushes([]pipeline.Commit{logRetry, addRetry}, map[string][]pipeline.Run{
					"log-retry": {{ID: 30433650, WorkflowName: "CI", Event: event}},
				}, keptSinceAugust)

				require.Equal(t, []pipeline.Push{{Newest: logRetry}, {Newest: addRetry}}, pushes)
			})
		}

		t.Run("a commit with no run of an event other than a pull request belongs to the push of the oldest newer commit with such a run that has it as an ancestor", func(t *testing.T) {
			addRetry := commitAt("add-retry", morning, "outside")
			logRetry := commitAt("log-retry", morning.Add(10*time.Minute), "add-retry")
			bumpGo := commitAt("bump-go", morning.Add(20*time.Minute), "log-retry")
			fixTypo := commitAt("fix-typo", morning.Add(30*time.Minute), "bump-go")

			pushes := pipeline.Pushes([]pipeline.Commit{fixTypo, bumpGo, logRetry, addRetry}, map[string][]pipeline.Run{
				"fix-typo":  {pushRun},
				"log-retry": {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: fixTypo, Older: []pipeline.Commit{bumpGo}},
				{Newest: logRetry, Older: []pipeline.Commit{addRetry}},
			}, pushes)
		})

		t.Run("the commits of a side branch that a merge commit brought in belong to the push of the merge commit, also when their times fall between older pushes and when they have runs of a pull request or of a push to their branch", func(t *testing.T) {
			base := commitAt("base", morning, "outside")
			sideFirst := commitAt("side-first", morning.Add(20*time.Minute), "base")
			mainFirst := commitAt("main-first", morning.Add(30*time.Minute), "base")
			sideSecond := commitAt("side-second", morning.Add(45*time.Minute), "side-first")
			mainSecond := commitAt("main-second", morning.Add(60*time.Minute), "main-first")
			merge := commitAt("merge", morning.Add(3*time.Hour), "main-second", "side-second")

			pushes := pipeline.Pushes([]pipeline.Commit{merge, mainSecond, sideSecond, mainFirst, sideFirst, base}, map[string][]pipeline.Run{
				"merge":       {pushRun},
				"main-second": {pushRun},
				"side-second": {pullRequestRun},
				"main-first":  {pushRun},
				"side-first":  {{ID: 30433710, WorkflowName: "CI", Event: "push"}},
				"base":        {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: merge, Older: []pipeline.Commit{sideSecond, sideFirst}},
				{Newest: mainSecond},
				{Newest: mainFirst},
				{Newest: base},
			}, pushes)
		})

		t.Run("a merge commit with no run that came in a push brings both of its parents into that push", func(t *testing.T) {
			base := commitAt("base", morning, "outside")
			mainFirst := commitAt("main-first", morning.Add(10*time.Minute), "base")
			sideFirst := commitAt("side-first", morning.Add(20*time.Minute), "base")
			merge := commitAt("merge", morning.Add(30*time.Minute), "main-first", "side-first")
			bumpGo := commitAt("bump-go", morning.Add(40*time.Minute), "merge")

			pushes := pipeline.Pushes([]pipeline.Commit{bumpGo, merge, sideFirst, mainFirst, base}, map[string][]pipeline.Run{
				"bump-go": {pushRun},
				"base":    {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: bumpGo, Older: []pipeline.Commit{merge, sideFirst, mainFirst}},
				{Newest: base},
			}, pushes)
		})

		t.Run("a side branch that two merges brought in gives each merge the commits that it brought in first", func(t *testing.T) {
			base := commitAt("base", morning, "outside")
			sideFirst := commitAt("side-first", morning.Add(10*time.Minute), "base")
			firstMerge := commitAt("first-merge", morning.Add(20*time.Minute), "base", "side-first")
			sideSecond := commitAt("side-second", morning.Add(30*time.Minute), "side-first")
			secondMerge := commitAt("second-merge", morning.Add(40*time.Minute), "first-merge", "side-second")

			pushes := pipeline.Pushes([]pipeline.Commit{secondMerge, sideSecond, firstMerge, sideFirst, base}, map[string][]pipeline.Run{
				"second-merge": {pushRun},
				"first-merge":  {pushRun},
				"base":         {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: secondMerge, Older: []pipeline.Commit{sideSecond}},
				{Newest: firstMerge, Older: []pipeline.Commit{sideFirst}},
				{Newest: base},
			}, pushes)
		})

		t.Run("the first-parent chain starts at the commit that no other commit has as a parent, also when a commit that a merge brought in has a newer time than the merge", func(t *testing.T) {
			base := commitAt("base", morning, "outside")
			mainFirst := commitAt("main-first", morning.Add(10*time.Minute), "base")
			merge := commitAt("merge", morning.Add(60*time.Minute), "main-first", "side-late")
			sideLate := commitAt("side-late", morning.Add(90*time.Minute), "base")

			pushes := pipeline.Pushes([]pipeline.Commit{sideLate, merge, mainFirst, base}, map[string][]pipeline.Run{
				"side-late":  {pushRun},
				"merge":      {pushRun},
				"main-first": {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: merge, Older: []pipeline.Commit{sideLate}},
				{Newest: mainFirst, Older: []pipeline.Commit{base}},
			}, pushes)
		})

		t.Run("a merge commit that no newest commit has as an ancestor, such as the newest commit before GitHub creates its runs, is the newest commit of a push with the commits of its side branch", func(t *testing.T) {
			base := commitAt("base", morning, "outside")
			mainFirst := commitAt("main-first", morning.Add(10*time.Minute), "base")
			sideFirst := commitAt("side-first", morning.Add(20*time.Minute), "base")
			merge := commitAt("merge", morning.Add(30*time.Minute), "main-first", "side-first")

			pushes := pipeline.Pushes([]pipeline.Commit{merge, sideFirst, mainFirst, base}, map[string][]pipeline.Run{
				"side-first": {pullRequestRun},
				"main-first": {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: merge, Older: []pipeline.Commit{sideFirst}},
				{Newest: mainFirst, Older: []pipeline.Commit{base}},
			}, pushes)
		})

		t.Run("the pushes come newest first by the time of their newest commits, whatever the order of the commits given, and the commits given keep their order", func(t *testing.T) {
			addRetry := commitAt("add-retry", morning, "outside")
			logRetry := commitAt("log-retry", morning.Add(10*time.Minute), "add-retry")
			bumpGo := commitAt("bump-go", morning.Add(20*time.Minute), "log-retry")
			given := []pipeline.Commit{addRetry, bumpGo, logRetry}

			pushes := pipeline.Pushes(given, map[string][]pipeline.Run{
				"bump-go":   {pushRun},
				"add-retry": {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: bumpGo, Older: []pipeline.Commit{logRetry}},
				{Newest: addRetry},
			}, pushes)
			require.Equal(t, []pipeline.Commit{addRetry, bumpGo, logRetry}, given)
		})

		t.Run("a commit with no run of an event other than a pull request, that no newer commit with such a run has as an ancestor, such as the newest commit before GitHub creates its runs, is a push of its own", func(t *testing.T) {
			addRetry := commitAt("add-retry", morning, "outside")
			logRetry := commitAt("log-retry", morning.Add(10*time.Minute), "add-retry")
			bumpGo := commitAt("bump-go", morning.Add(20*time.Minute), "log-retry")

			pushes := pipeline.Pushes([]pipeline.Commit{bumpGo, logRetry, addRetry}, map[string][]pipeline.Run{
				"log-retry": {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: bumpGo},
				{Newest: logRetry, Older: []pipeline.Commit{addRetry}},
			}, pushes)
		})

		t.Run("a commit with no run from before the oldest run that the store keeps is a push of its own, because the server can have deleted its runs, and a commit with a run of a pull request or from the time of the oldest kept run is not", func(t *testing.T) {
			runsDeletedEarlier := commitAt("runs-deleted-earlier", keptSinceAugust.Add(-time.Hour), "outside")
			runsDeletedLater := commitAt("runs-deleted-later", keptSinceAugust.Add(-time.Nanosecond), "runs-deleted-earlier")
			reviewedBefore := commitAt("reviewed-before", keptSinceAugust.Add(-time.Nanosecond), "runs-deleted-later")
			atTheLimit := commitAt("at-the-limit", keptSinceAugust, "reviewed-before")
			pushed := commitAt("pushed", keptSinceAugust.Add(time.Hour), "at-the-limit")

			pushes := pipeline.Pushes([]pipeline.Commit{pushed, atTheLimit, reviewedBefore, runsDeletedLater, runsDeletedEarlier}, map[string][]pipeline.Run{
				"pushed":          {pushRun},
				"reviewed-before": {pullRequestRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: pushed, Older: []pipeline.Commit{atTheLimit, reviewedBefore}},
				{Newest: runsDeletedLater},
				{Newest: runsDeletedEarlier},
			}, pushes)
		})

		t.Run("a push whose commits have times that do not follow their parents keeps its older commits, because the walk from a newer push stops at the newest commit of another push", func(t *testing.T) {
			addRetry := commitAt("add-retry", morning.Add(50*time.Minute), "outside")
			logRetry := commitAt("log-retry", morning.Add(60*time.Minute), "add-retry")
			bumpGo := commitAt("bump-go", morning, "log-retry")
			fixTypo := commitAt("fix-typo", morning.Add(5*time.Minute), "bump-go")

			pushes := pipeline.Pushes([]pipeline.Commit{logRetry, addRetry, fixTypo, bumpGo}, map[string][]pipeline.Run{
				"log-retry": {pushRun},
				"fix-typo":  {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: logRetry, Older: []pipeline.Commit{addRetry}},
				{Newest: fixTypo, Older: []pipeline.Commit{bumpGo}},
			}, pushes)
		})

		t.Run("a commit pushed alone with no run, under a push whose newest commit has runs, counts as an older commit of that push, because no record of the push tells them apart", func(t *testing.T) {
			addRetry := commitAt("add-retry", morning, "outside")
			pushedAlone := commitAt("pushed-alone", morning.Add(10*time.Minute), "add-retry")
			bumpGo := commitAt("bump-go", morning.Add(2*time.Hour), "pushed-alone")

			pushes := pipeline.Pushes([]pipeline.Commit{bumpGo, pushedAlone, addRetry}, map[string][]pipeline.Run{
				"bump-go":   {pushRun},
				"add-retry": {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{
				{Newest: bumpGo, Older: []pipeline.Commit{pushedAlone}},
				{Newest: addRetry},
			}, pushes)
		})

		t.Run("a parent that is not among the commits given ends the walk there", func(t *testing.T) {
			addRetry := commitAt("add-retry", morning, "outside")
			bumpGo := commitAt("bump-go", morning.Add(20*time.Minute), "not-given")

			pushes := pipeline.Pushes([]pipeline.Commit{bumpGo, addRetry}, map[string][]pipeline.Run{
				"bump-go": {pushRun},
			}, keptSinceAugust)

			require.Equal(t, []pipeline.Push{{Newest: bumpGo}, {Newest: addRetry}}, pushes)
		})

		t.Run("a repository with no run at all has one push for each commit, newest first, down to its first commit, which has no parent", func(t *testing.T) {
			addRetry := commitAt("add-retry", morning)
			logRetry := commitAt("log-retry", morning.Add(10*time.Minute), "add-retry")
			bumpGo := commitAt("bump-go", morning.Add(20*time.Minute), "log-retry")

			pushes := pipeline.Pushes([]pipeline.Commit{bumpGo, logRetry, addRetry}, nil, keptSinceAugust)

			require.Equal(t, []pipeline.Push{{Newest: bumpGo}, {Newest: logRetry}, {Newest: addRetry}}, pushes)
		})

		t.Run("no commits give no pushes", func(t *testing.T) {
			pushes := pipeline.Pushes(nil, nil, keptSinceAugust)

			require.Empty(t, pushes)
		})
	})

	t.Run("holds", func(t *testing.T) {
		addRetry := commitAt("add-retry", morning, "outside")
		logRetry := commitAt("log-retry", morning.Add(10*time.Minute), "add-retry")
		push := pipeline.Push{Newest: logRetry, Older: []pipeline.Commit{addRetry}}

		t.Run("a push holds its newest commit and each of its older commits", func(t *testing.T) {
			require.True(t, push.Holds(logRetry.SHA))
			require.True(t, push.Holds(addRetry.SHA))
		})

		t.Run("a push does not hold a commit of another push", func(t *testing.T) {
			require.False(t, push.Holds(commitAt("bump-go", morning.Add(time.Hour), "log-retry").SHA))
		})
	})
}

func commitAt(sha string, committedAt time.Time, parents ...string) pipeline.Commit {
	return pipeline.Commit{SHA: sha, Subject: "Change " + sha, Author: "Ada Lovelace", CommittedAt: committedAt, Parents: parents}
}
