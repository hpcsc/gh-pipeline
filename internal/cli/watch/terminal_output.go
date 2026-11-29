package watch

import (
	"io"
	"strings"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
)

const (
	enterAlternateScreen = "\x1b[?1049h"
	leaveAlternateScreen = "\x1b[?1049l"
	autoWrapOff          = "\x1b[?7l"
	autoWrapOn           = "\x1b[?7h"
	toTopLeft            = "\x1b[H"
	eraseLine            = "\x1b[2K"
	eraseToScreenEnd     = "\x1b[J"
)

type terminalOutput struct {
	out io.Writer
}

var _ output = terminalOutput{}

func (t terminalOutput) start() {
	_, _ = io.WriteString(t.out, enterAlternateScreen+autoWrapOff)
}

func (t terminalOutput) refreshed(r *refresh) {
	t.draw(r, "")
}

func (t terminalOutput) refreshFailed(last *refresh, err error, at time.Time) {
	var line strings.Builder
	_ = text.WriteRefreshError(&line, err, at, refreshEvery)
	t.draw(last, line.String())
}

func (t terminalOutput) end(last *refresh) error {
	t.toNormalScreen()
	return last.writeWithResult(t.out)
}

func (t terminalOutput) stop(last *refresh) error {
	t.toNormalScreen()
	if last == nil {
		return nil
	}
	return last.write(t.out)
}

func (t terminalOutput) toNormalScreen() {
	_, _ = io.WriteString(t.out, autoWrapOn+leaveAlternateScreen)
}

func (t terminalOutput) draw(last *refresh, under string) {
	var screen strings.Builder
	if last != nil {
		_ = last.write(&screen)
	}
	screen.WriteString(under)

	drawn := toTopLeft
	for _, line := range strings.SplitAfter(screen.String(), "\n") {
		if line != "" {
			drawn += eraseLine + line
		}
	}
	_, _ = io.WriteString(t.out, drawn+eraseToScreenEnd)
}
