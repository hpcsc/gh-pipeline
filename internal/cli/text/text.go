package text

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/rivo/uniseg"
)

const shortestWaitShown = 2 * time.Second

func Write(w io.Writer, p pipeline.Pipeline, now time.Time) error {
	var out strings.Builder
	if p.SelectedPullRequest != nil {
		out.WriteString(pullRequestLine(*p.SelectedPullRequest))
	}
	out.WriteString(commitLine(p.Commit) + "\n")
	switch {
	case len(p.Runs) > 0:
		for _, run := range p.Runs {
			out.WriteString(runLines(run, 0, now))
		}
	case p.PushedWith != nil:
		out.WriteString("This commit came in one push with a newer commit. GitHub ran the workflows of the push for the newer commit:\n")
		out.WriteString(commitLine(*p.PushedWith))
	default:
		out.WriteString("GitHub has no workflow run for this commit yet.\n")
	}
	out.WriteString(reachedEnvironmentsLine(p))
	if len(p.OtherRuns) > 0 {
		out.WriteString("\nOther runs on this SHA\n")
		out.WriteString("GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.\n")
		for _, run := range p.OtherRuns {
			out.WriteString(runLines(run, 0, now))
		}
	}

	_, err := io.WriteString(w, out.String())
	return err
}

func pullRequestLine(pullRequest pipeline.SelectedPullRequest) string {
	fields := []string{fmt.Sprintf("#%d", pullRequest.Number), withoutControlCharacters(pullRequest.Title)}
	switch pullRequest.Phase() {
	case pipeline.PullRequestMerged:
		fields = append(fields, "merged into "+withoutControlCharacters(pullRequest.BaseBranch), "head "+pipeline.Commit{SHA: pullRequest.HeadSHA}.ShortSHA())
	case pipeline.PullRequestClosedWithNoMerge:
		fields = append(fields, "closed")
	default:
		fields = append(fields, "open")
	}
	fields = append(fields, pullRequest.URL)
	return strings.Join(fields, "  ") + "\n"
}

func commitLine(commit pipeline.Commit) string {
	return commit.ShortSHA() + "  " + withoutControlCharacters(commit.Subject) + "\n"
}

func runLines(run pipeline.Run, depth int, now time.Time) string {
	var lines strings.Builder
	lines.WriteString(runLine(run, depth, now))
	lines.WriteString(jobLines(run, depth, now))
	for _, downstream := range run.Downstream {
		lines.WriteString(runLines(downstream, depth+1, now))
	}
	return lines.String()
}

func runLine(run pipeline.Run, depth int, now time.Time) string {
	fields := []string{
		Icon(run.State()) + " " + withoutControlCharacters(run.WorkflowName),
		"[" + run.Event + "]",
		RunTimeOrStatus(run, now),
	}
	if run.Attempt > 1 {
		fields = append(fields, fmt.Sprintf("attempt %d", run.Attempt))
	}
	fields = append(fields, UpstreamMarks(run)...)
	if run.Manual() {
		fields = append(fields, "manual run by "+run.Actor)
	}
	fields = append(fields, run.URL)

	indent := ""
	if depth > 0 {
		indent = strings.Repeat(" ", 4*depth-2) + "└ "
	}
	return indent + strings.Join(fields, "  ") + "\n"
}

func UpstreamMarks(run pipeline.Run) []string {
	switch {
	case run.Rule == pipeline.NamedInRunName:
		return []string{"exact"}
	case run.Rule == pipeline.EndedLast:
		return []string{"derived"}
	case run.Rule == pipeline.EarlierAttempt:
		return []string{"derived", "earlier attempt"}
	case run.UpstreamNotFound():
		return []string{"upstream run not found"}
	default:
		return nil
	}
}

func jobLines(run pipeline.Run, depth int, now time.Time) string {
	groups := run.JobGroups()
	slices.SortStableFunc(groups, func(a, b pipeline.JobGroup) int { return cmp.Compare(a.Stage, b.Stage) })
	showsStages := slices.ContainsFunc(groups, func(group pipeline.JobGroup) bool { return group.YAMLJob != nil })

	var stageNumbers, nameCells, runTimes, waits, environments, afters []string
	var stageNumberWidth, nameColumnWidth, runTimeWidth, waitWidth, environmentWidth int
	add := func(stageNumber, nameCell, runTime, wait, environment, after string) {
		stageNumbers = append(stageNumbers, stageNumber)
		nameCells = append(nameCells, nameCell)
		runTimes = append(runTimes, runTime)
		waits = append(waits, wait)
		environments = append(environments, environment)
		afters = append(afters, after)
		stageNumberWidth = max(stageNumberWidth, len(stageNumber))
		nameColumnWidth = max(nameColumnWidth, uniseg.StringWidth(nameCell))
		runTimeWidth = max(runTimeWidth, utf8.RuneCountInString(runTime))
		waitWidth = max(waitWidth, len(wait))
		environmentWidth = max(environmentWidth, uniseg.StringWidth(environment))
	}

	previousStage := 0
	for _, group := range groups {
		stageNumber := ""
		if group.Stage != previousStage {
			stageNumber = strconv.Itoa(group.Stage)
			previousStage = group.Stage
		}
		after := ""
		if needs := group.Needs(); len(needs) > 0 {
			after = "  after " + withoutControlCharacters(strings.Join(needs, ", "))
		}
		if len(group.Jobs) == 1 {
			job := group.Jobs[0]
			add(stageNumber, jobNameCell(job), JobRunTimeOrStatus(job, now), waitText(job.WaitTime(now)), jobEnvironmentText(job), after)
			continue
		}
		environment := ""
		if names := group.EnvironmentNames(); len(names) > 0 {
			environment = "  → " + withoutControlCharacters(strings.Join(names, ", "))
		}
		add(stageNumber, groupNameCell(group), groupRunTimeOrStatus(group, now), waitText(group.WaitTime(now)), environment, after)
		for _, job := range group.Jobs {
			if job.State() == pipeline.Failure {
				add("", "  "+jobNameCell(job), JobRunTimeOrStatus(job, now), waitText(job.WaitTime(now)), jobEnvironmentText(job), "")
			}
		}
	}

	indent := strings.Repeat(" ", 4*(depth+1))
	var lines strings.Builder
	for i := range nameCells {
		stageNumber := ""
		if showsStages {
			stageNumber = fmt.Sprintf("%*s ", stageNumberWidth, stageNumbers[i])
		}
		padding := strings.Repeat(" ", nameColumnWidth-uniseg.StringWidth(nameCells[i]))
		wait, environment := waits[i], environments[i]
		if environment != "" || afters[i] != "" {
			wait += strings.Repeat(" ", waitWidth-len(wait))
		}
		if afters[i] != "" {
			environment += strings.Repeat(" ", environmentWidth-uniseg.StringWidth(environment))
		}
		fmt.Fprintf(&lines, "%s%s%s%s  %*s%s%s%s\n", indent, stageNumber, nameCells[i], padding, runTimeWidth, runTimes[i], wait, environment, afters[i])
	}
	return lines.String()
}

func jobNameCell(job pipeline.Job) string {
	return Icon(job.State()) + " " + withoutControlCharacters(job.Name)
}

func jobEnvironmentText(job pipeline.Job) string {
	if environment, deployJob := job.EnvironmentWithMatrixValues(); deployJob {
		return "  → " + withoutControlCharacters(environment.NameWithMatrixValues())
	}
	return ""
}

func groupNameCell(group pipeline.JobGroup) string {
	icons := make([]string, len(group.Jobs))
	for i, job := range group.Jobs {
		icons[i] = Icon(job.State())
	}
	return fmt.Sprintf("%s %s  %s  %d jobs", Icon(group.State()), withoutControlCharacters(group.YAMLJob.Name), strings.Join(icons, " "), len(group.Jobs))
}

func groupRunTimeOrStatus(group pipeline.JobGroup, now time.Time) string {
	runTime, started := group.RunTime(now)
	return runTimeOrStatus(group.Skipped(), runTime, started, group.Status())
}

func waitText(waitTime time.Duration, waited bool) string {
	if !waited || waitTime < shortestWaitShown {
		return ""
	}
	return "  wait " + Duration(waitTime)
}

func reachedEnvironmentsLine(p pipeline.Pipeline) string {
	if reachedEnvironments := p.ReachedEnvironments(); len(reachedEnvironments) > 0 {
		line := "\nLive after"
		for _, reached := range reachedEnvironments {
			line += "  " + withoutControlCharacters(reached.Environment.NameWithMatrixValues()) + " " + Duration(reached.TimeToReach)
		}
		return line + "\n"
	}
	if p.EndedWithOnlyUnsuccessfulDeployJobs() {
		return "\nThis commit reached no environment, because each deploy job failed, was cancelled or was skipped.\n"
	}
	return ""
}

func Icon(state pipeline.State) string {
	switch state {
	case pipeline.InProgress:
		return "●"
	case pipeline.Queued:
		return "○"
	case pipeline.Success:
		return "✓"
	case pipeline.Skipped:
		return "–"
	case pipeline.Cancelled:
		return "⊘"
	default:
		return "✗"
	}
}

func RunTimeOrStatus(run pipeline.Run, now time.Time) string {
	runTime, started := run.RunTime(now)
	return runTimeOrStatus(run.Skipped(), runTime, started, run.Status)
}

func JobRunTimeOrStatus(job pipeline.Job, now time.Time) string {
	runTime, started := job.RunTime(now)
	return runTimeOrStatus(job.Skipped(), runTime, started, job.Status)
}

func runTimeOrStatus(skipped bool, runTime time.Duration, started bool, status string) string {
	switch {
	case skipped:
		return "skipped"
	case !started:
		return status
	default:
		return Duration(runTime)
	}
}

func Duration(duration time.Duration) string {
	seconds := int(max(duration, 0) / time.Second)
	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds", seconds)
	case seconds < 60*60:
		return fmt.Sprintf("%dm %02ds", seconds/60, seconds%60)
	default:
		return fmt.Sprintf("%dh %02dm", seconds/(60*60), seconds%(60*60)/60)
	}
}

func withoutControlCharacters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
