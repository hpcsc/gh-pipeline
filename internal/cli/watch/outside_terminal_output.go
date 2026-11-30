package watch

import (
	"io"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
)

type outsideTerminalOutput struct {
	out    io.Writer
	errOut io.Writer
}

var _ output = outsideTerminalOutput{}

func (o outsideTerminalOutput) start() {}

func (o outsideTerminalOutput) refreshed(*refresh) {}

func (o outsideTerminalOutput) refreshFailed(_ *refresh, err error, at time.Time) {
	_ = text.WriteRefreshError(o.errOut, err, at, refreshEvery)
}

func (o outsideTerminalOutput) end(last *refresh) error {
	return last.writeWithResult(o.out, text.NoColors)
}

func (o outsideTerminalOutput) stop(last *refresh) error {
	if last == nil {
		return nil
	}
	return last.write(o.out, text.NoColors)
}
