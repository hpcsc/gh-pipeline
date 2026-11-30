package text

import "github.com/hpcsc/gh-pipeline/internal/pipeline"

type Colors struct {
	bold, dim, red, green, yellow, cyan, gray, reset string
}

var (
	NoColors       = Colors{}
	TerminalColors = Colors{
		bold:   "\x1b[1m",
		dim:    "\x1b[2m",
		red:    "\x1b[31m",
		green:  "\x1b[32m",
		yellow: "\x1b[33m",
		cyan:   "\x1b[36m",
		gray:   "\x1b[90m",
		reset:  "\x1b[0m",
	}
)

func (c Colors) style(code, s string) string {
	if code == "" || s == "" {
		return s
	}
	return code + s + c.reset
}

func (c Colors) state(state pipeline.State, s string) string {
	switch state {
	case pipeline.Success:
		return c.style(c.green, s)
	case pipeline.InProgress, pipeline.Queued:
		return c.style(c.yellow, s)
	case pipeline.Skipped, pipeline.Cancelled:
		return c.style(c.gray, s)
	default:
		return c.style(c.red, s)
	}
}

func (c Colors) runTime(state pipeline.State, s string) string {
	if state == pipeline.Success {
		return s
	}
	return c.state(state, s)
}
