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

func Write(w io.Writer, p pipeline.Pipeline, now time.Time, colors Colors) error {
	var out strings.Builder
	if p.SelectedPullRequest != nil {
		out.WriteString(pullRequestLine(*p.SelectedPullRequest, colors))
	}
	out.WriteString(commitLine(p.Commit, colors) + "\n")
	switch {
	case len(p.Runs) > 0:
		for _, run := range p.Runs {
			out.WriteString(runLines(run, 0, now, colors))
		}
	case p.PushedWith != nil:
		out.WriteString("This commit came in one push with a newer commit. GitHub ran the workflows of the push for the newer commit:\n")
		out.WriteString(commitLine(*p.PushedWith, colors))
	default:
		out.WriteString("GitHub has no workflow run for this commit yet.\n")
	}
	out.WriteString(reachedEnvironmentsLine(p, colors))
	if len(p.OtherRuns) > 0 {
		out.WriteString("\n" + colors.style(colors.bold, "Other runs on this SHA") + "\n")
		out.WriteString("GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.\n")
		for _, run := range p.OtherRuns {
			out.WriteString(runLines(run, 0, now, colors))
		}
	}

	_, err := io.WriteString(w, out.String())
	return err
}

func pullRequestLine(pullRequest pipeline.SelectedPullRequest, colors Colors) string {
	fields := []string{fmt.Sprintf("#%d", pullRequest.Number), withoutControlCharacters(pullRequest.Title)}
	switch pullRequest.Phase() {
	case pipeline.PullRequestMerged:
		fields = append(fields, "merged into "+withoutControlCharacters(pullRequest.BaseBranch), "head "+pipeline.Commit{SHA: pullRequest.HeadSHA}.ShortSHA())
	case pipeline.PullRequestClosedWithNoMerge:
		fields = append(fields, "closed")
	default:
		fields = append(fields, "open")
	}
	fields = append(fields, colors.style(colors.dim, pullRequest.URL))
	return strings.Join(fields, "  ") + "\n"
}

func commitLine(commit pipeline.Commit, colors Colors) string {
	return colors.style(colors.yellow, commit.ShortSHA()) + "  " + colors.style(colors.bold, withoutControlCharacters(commit.Subject)) + "\n"
}

func runLines(run pipeline.Run, depth int, now time.Time, colors Colors) string {
	var lines strings.Builder
	lines.WriteString(runLine(run, depth, now, colors))
	lines.WriteString(jobLines(run, depth, now, colors))
	for _, downstream := range run.Downstream {
		lines.WriteString(runLines(downstream, depth+1, now, colors))
	}
	return lines.String()
}

func runLine(run pipeline.Run, depth int, now time.Time, colors Colors) string {
	state := run.State()
	fields := []string{
		colors.state(state, Icon(state)) + " " + colors.style(colors.bold, withoutControlCharacters(run.WorkflowName)),
		colors.style(colors.dim, "["+run.Event+"]"),
		colors.runTime(state, RunTimeOrStatus(run, now)),
	}
	if run.Attempt > 1 {
		fields = append(fields, fmt.Sprintf("attempt %d", run.Attempt))
	}
	for _, mark := range UpstreamMarks(run) {
		fields = append(fields, colors.style(colors.dim, mark))
	}
	if run.Manual() {
		fields = append(fields, colors.style(colors.dim, "manual run by "+run.Actor))
	}
	fields = append(fields, colors.style(colors.dim, run.URL))

	indent := ""
	if depth > 0 {
		indent = strings.Repeat(" ", 4*depth-2) + colors.style(colors.dim, "└") + " "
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

type cell struct {
	plain, colored string
}

func spaced(text string, color func(string) string) cell {
	if text == "" {
		return cell{}
	}
	return cell{plain: "  " + text, colored: "  " + color(text)}
}

type jobLine struct {
	stageNumber                             string
	name, runTime, wait, environment, after cell
}

func jobLines(run pipeline.Run, depth int, now time.Time, colors Colors) string {
	groups := run.JobGroups()
	slices.SortStableFunc(groups, func(a, b pipeline.JobGroup) int { return cmp.Compare(a.Stage, b.Stage) })
	showsStages := slices.ContainsFunc(groups, func(group pipeline.JobGroup) bool { return group.YAMLJob != nil })
	dim := func(s string) string { return colors.style(colors.dim, s) }
	cyan := func(s string) string { return colors.style(colors.cyan, s) }

	var lines []jobLine
	previousStage := 0
	for _, group := range groups {
		stageNumber := ""
		if group.Stage != previousStage {
			stageNumber = strconv.Itoa(group.Stage)
			previousStage = group.Stage
		}
		after := ""
		if needs := group.Needs(); len(needs) > 0 {
			after = "after " + withoutControlCharacters(strings.Join(needs, ", "))
		}
		if len(group.Jobs) == 1 {
			job := group.Jobs[0]
			lines = append(lines, jobLine{stageNumber: stageNumber, name: jobNameCell(job, colors), runTime: jobRunTimeCell(job, now, colors),
				wait: spaced(waitText(job.WaitTime(now)), dim), environment: spaced(jobEnvironmentText(job), cyan), after: spaced(after, dim)})
			continue
		}
		environment := ""
		if names := group.EnvironmentNames(); len(names) > 0 {
			environment = "→ " + withoutControlCharacters(strings.Join(names, ", "))
		}
		lines = append(lines, jobLine{stageNumber: stageNumber, name: groupNameCell(group, colors), runTime: groupRunTimeCell(group, now, colors),
			wait: spaced(waitText(group.WaitTime(now)), dim), environment: spaced(environment, cyan), after: spaced(after, dim)})
		for _, job := range group.Jobs {
			if job.State() == pipeline.Failure {
				name := jobNameCell(job, colors)
				lines = append(lines, jobLine{name: cell{plain: "  " + name.plain, colored: "  " + name.colored}, runTime: jobRunTimeCell(job, now, colors),
					wait: spaced(waitText(job.WaitTime(now)), dim), environment: spaced(jobEnvironmentText(job), cyan)})
			}
		}
	}

	var stageNumberWidth, nameColumnWidth, runTimeWidth, waitWidth, environmentWidth int
	for _, line := range lines {
		stageNumberWidth = max(stageNumberWidth, len(line.stageNumber))
		nameColumnWidth = max(nameColumnWidth, uniseg.StringWidth(line.name.plain))
		runTimeWidth = max(runTimeWidth, utf8.RuneCountInString(line.runTime.plain))
		waitWidth = max(waitWidth, len(line.wait.plain))
		environmentWidth = max(environmentWidth, uniseg.StringWidth(line.environment.plain))
	}

	indent := strings.Repeat(" ", 4*(depth+1))
	var written strings.Builder
	for _, line := range lines {
		stageNumber := ""
		if showsStages {
			stageNumber = strings.Repeat(" ", stageNumberWidth-len(line.stageNumber)) + dim(line.stageNumber) + " "
		}
		name := line.name.colored + strings.Repeat(" ", nameColumnWidth-uniseg.StringWidth(line.name.plain))
		runTime := strings.Repeat(" ", runTimeWidth-utf8.RuneCountInString(line.runTime.plain)) + line.runTime.colored
		wait, environment := line.wait.colored, line.environment.colored
		if line.environment.plain != "" || line.after.plain != "" {
			wait += strings.Repeat(" ", waitWidth-len(line.wait.plain))
		}
		if line.after.plain != "" {
			environment += strings.Repeat(" ", environmentWidth-uniseg.StringWidth(line.environment.plain))
		}
		fmt.Fprintf(&written, "%s%s%s  %s%s%s%s\n", indent, stageNumber, name, runTime, wait, environment, line.after.colored)
	}
	return written.String()
}

func jobNameCell(job pipeline.Job, colors Colors) cell {
	icon, name := Icon(job.State()), withoutControlCharacters(job.Name)
	return cell{plain: icon + " " + name, colored: colors.state(job.State(), icon) + " " + name}
}

func jobRunTimeCell(job pipeline.Job, now time.Time, colors Colors) cell {
	runTime := JobRunTimeOrStatus(job, now)
	return cell{plain: runTime, colored: colors.runTime(job.State(), runTime)}
}

func jobEnvironmentText(job pipeline.Job) string {
	if environment, deployJob := job.EnvironmentWithMatrixValues(); deployJob {
		return "→ " + withoutControlCharacters(environment.NameWithMatrixValues())
	}
	return ""
}

func groupNameCell(group pipeline.JobGroup, colors Colors) cell {
	plainIcons := make([]string, len(group.Jobs))
	coloredIcons := make([]string, len(group.Jobs))
	for i, job := range group.Jobs {
		plainIcons[i] = Icon(job.State())
		coloredIcons[i] = colors.state(job.State(), plainIcons[i])
	}
	icon, name, count := Icon(group.State()), withoutControlCharacters(group.YAMLJob.Name), fmt.Sprintf("%d jobs", len(group.Jobs))
	return cell{
		plain:   fmt.Sprintf("%s %s  %s  %s", icon, name, strings.Join(plainIcons, " "), count),
		colored: fmt.Sprintf("%s %s  %s  %s", colors.state(group.State(), icon), name, strings.Join(coloredIcons, " "), count),
	}
}

func groupRunTimeCell(group pipeline.JobGroup, now time.Time, colors Colors) cell {
	runTime, started := group.RunTime(now)
	shown := runTimeOrStatus(group.Skipped(), runTime, started, group.Status())
	return cell{plain: shown, colored: colors.runTime(group.State(), shown)}
}

func waitText(waitTime time.Duration, waited bool) string {
	if !waited || waitTime < shortestWaitShown {
		return ""
	}
	return "wait " + Duration(waitTime)
}

func reachedEnvironmentsLine(p pipeline.Pipeline, colors Colors) string {
	if reachedEnvironments := p.ReachedEnvironments(); len(reachedEnvironments) > 0 {
		line := "\n" + colors.style(colors.bold, "Live after")
		for _, reached := range reachedEnvironments {
			line += "  " + colors.style(colors.green, withoutControlCharacters(reached.Environment.NameWithMatrixValues())) + " " + Duration(reached.TimeToReach)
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
