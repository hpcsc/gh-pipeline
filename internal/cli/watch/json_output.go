package watch

import (
	"io"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/document"
	"github.com/hpcsc/gh-pipeline/internal/cli/text"
)

type jsonOutput struct {
	filter document.Filter
	out    io.Writer
	errOut io.Writer
}

var _ output = jsonOutput{}

func (j jsonOutput) start() {}

func (j jsonOutput) refreshed(*refresh) {}

func (j jsonOutput) refreshFailed(_ *refresh, err error, at time.Time) {
	_ = text.WriteRefreshError(j.errOut, err, at, refreshEvery)
}

func (j jsonOutput) end(last *refresh) error {
	return j.filter.Write(j.out, last.pipeline)
}

func (j jsonOutput) stop(*refresh) error {
	return nil
}
