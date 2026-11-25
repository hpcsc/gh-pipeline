package text

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

func Write(w io.Writer, p pipeline.Pipeline, now time.Time) error {
	var out strings.Builder
	fmt.Fprintf(&out, "%s  %s\n", p.Commit.ShortSHA(), withoutControlCharacters(p.Commit.Subject))
	if len(p.Runs) > 0 {
		out.WriteString("\n")
	}
	for _, run := range p.Runs {
		out.WriteString(runLine(run, now))
	}

	_, err := io.WriteString(w, out.String())
	return err
}

func runLine(run pipeline.Run, now time.Time) string {
	runTime, started := run.RunTime(now)
	fields := []string{
		statusIcon(run.Status, run.Conclusion) + " " + withoutControlCharacters(run.WorkflowName),
		"[" + run.Event + "]",
		runTimeOrStatus(run.Skipped(), runTime, started, run.Status),
	}
	if run.Attempt > 1 {
		fields = append(fields, fmt.Sprintf("attempt %d", run.Attempt))
	}
	fields = append(fields, run.URL)

	return strings.Join(fields, "  ") + "\n"
}

func statusIcon(status, conclusion string) string {
	if status == "in_progress" {
		return "●"
	}
	if status != "completed" {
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
