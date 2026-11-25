package text

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/rivo/uniseg"
)

func Write(w io.Writer, p pipeline.Pipeline, now time.Time) error {
	var out strings.Builder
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

func commitLine(commit pipeline.Commit) string {
	return commit.ShortSHA() + "  " + withoutControlCharacters(commit.Subject) + "\n"
}

func runLines(run pipeline.Run, depth int, now time.Time) string {
	var lines strings.Builder
	lines.WriteString(runLine(run, depth, now))
	lines.WriteString(jobLines(run.Jobs, depth, now))
	for _, downstream := range run.Downstream {
		lines.WriteString(runLines(downstream, depth+1, now))
	}
	return lines.String()
}

func runLine(run pipeline.Run, depth int, now time.Time) string {
	runTime, started := run.RunTime(now)
	fields := []string{
		statusIcon(run.Conclusion, started) + " " + withoutControlCharacters(run.WorkflowName),
		"[" + run.Event + "]",
		runTimeOrStatus(run.Skipped(), runTime, started, run.Status),
	}
	if run.Attempt > 1 {
		fields = append(fields, fmt.Sprintf("attempt %d", run.Attempt))
	}
	if run.Rule != "" {
		fields = append(fields, "derived")
	}
	if run.Rule == pipeline.EarlierAttempt {
		fields = append(fields, "earlier attempt")
	}
	if run.UpstreamNotFound() {
		fields = append(fields, "upstream run not found")
	}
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

func jobLines(jobs []pipeline.Job, depth int, now time.Time) string {
	icons := make([]string, len(jobs))
	names := make([]string, len(jobs))
	runTimes := make([]string, len(jobs))
	var nameWidth, runTimeWidth int
	for i, job := range jobs {
		runTime, started := job.RunTime(now)
		icons[i] = statusIcon(job.Conclusion, started)
		names[i] = withoutControlCharacters(job.Name)
		runTimes[i] = runTimeOrStatus(job.Skipped(), runTime, started, job.Status)
		nameWidth = max(nameWidth, uniseg.StringWidth(names[i]))
		runTimeWidth = max(runTimeWidth, utf8.RuneCountInString(runTimes[i]))
	}

	indent := strings.Repeat(" ", 4*(depth+1))
	var lines strings.Builder
	for i := range jobs {
		padding := strings.Repeat(" ", nameWidth-uniseg.StringWidth(names[i]))
		fmt.Fprintf(&lines, "%s%s %s%s  %*s\n", indent, icons[i], names[i], padding, runTimeWidth, runTimes[i])
	}
	return lines.String()
}

func statusIcon(conclusion string, started bool) string {
	switch {
	case conclusion == "" && started:
		return "●"
	case conclusion == "":
		return "○"
	}

	switch conclusion {
	case "success":
		return "✓"
	case "skipped", "neutral":
		return "–"
	case "cancelled":
		return "⊘"
	default:
		return "✗"
	}
}

func runTimeOrStatus(skipped bool, runTime time.Duration, started bool, status string) string {
	switch {
	case skipped:
		return "skipped"
	case !started:
		return status
	default:
		return formatRunTime(runTime)
	}
}

func formatRunTime(runTime time.Duration) string {
	seconds := int(max(runTime, 0) / time.Second)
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
