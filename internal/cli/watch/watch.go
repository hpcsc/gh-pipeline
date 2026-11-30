package watch

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/document"
	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

const (
	refreshEvery            = 15 * time.Second
	completedRefreshesToEnd = 3
	endsAtOnceAfter         = time.Minute
	waitForFirstRun         = 5 * time.Minute
)

var errStopped = errors.New("the watch stopped before the pipeline ended")

type output interface {
	start()
	refreshed(r *refresh)
	refreshFailed(last *refresh, err error, at time.Time)
	end(last *refresh) error
	stop(last *refresh) error
}

type Watch struct {
	read   func(context.Context) (pipeline.Pipeline, error)
	output output
}

func InTerminal(read func(context.Context) (pipeline.Pipeline, error), out io.Writer, colors text.Colors) *Watch {
	return &Watch{read: read, output: terminalOutput{out: out, colors: colors}}
}

func OutsideTerminal(read func(context.Context) (pipeline.Pipeline, error), out io.Writer, errOut io.Writer) *Watch {
	return &Watch{read: read, output: outsideTerminalOutput{out: out, errOut: errOut}}
}

func AsJSON(read func(context.Context) (pipeline.Pipeline, error), filter document.Filter, out io.Writer, errOut io.Writer) *Watch {
	return &Watch{read: read, output: jsonOutput{filter: filter, out: out, errOut: errOut}}
}

func (w *Watch) Run(ctx context.Context) (pipeline.Pipeline, error) {
	started := time.Now()
	w.output.start()
	var last *refresh
	var completedInARow int
	for {
		read, err := w.read(ctx)
		at := time.Now()
		switch {
		case ctx.Err() != nil:
			return w.stop(last, errStopped)
		case w.isStoppingAnswer(err):
			return w.stop(last, err)
		case err != nil:
			completedInARow = 0
			w.output.refreshFailed(last, err, at)
		default:
			last = &refresh{pipeline: read, at: at}
			if last.everyRunCompleted() {
				completedInARow++
			} else {
				completedInARow = 0
			}
			if w.mustEnd(last, completedInARow, at.Sub(started)) {
				return last.pipeline, w.output.end(last)
			}
			w.output.refreshed(last)
		}

		select {
		case <-ctx.Done():
			return w.stop(last, errStopped)
		case <-time.After(refreshEvery):
		}
	}
}

func (w *Watch) isStoppingAnswer(err error) bool {
	_, limited := errors.AsType[*github.RateLimitRefusal](err)
	return limited || errors.Is(err, github.ErrTokenRefused) || errors.Is(err, github.ErrForbidden) || errors.Is(err, github.ErrNotFound)
}

func (w *Watch) mustEnd(last *refresh, completedInARow int, watched time.Duration) bool {
	if last.pipeline.RunCount() == 0 {
		return last.pipeline.PushedWith != nil || watched >= waitForFirstRun
	}
	return completedInARow >= completedRefreshesToEnd || last.pipelineEndedMoreThan(endsAtOnceAfter)
}

func (w *Watch) stop(last *refresh, err error) (pipeline.Pipeline, error) {
	var stopped pipeline.Pipeline
	if last != nil {
		stopped = last.pipeline
	}
	if writeErr := w.output.stop(last); writeErr != nil {
		return stopped, errors.Join(err, writeErr)
	}
	return stopped, err
}

type refresh struct {
	pipeline pipeline.Pipeline
	at       time.Time
}

func (r *refresh) everyRunCompleted() bool {
	_, completed := r.pipeline.EndedAt()
	return completed
}

func (r *refresh) pipelineEndedMoreThan(before time.Duration) bool {
	ended, completed := r.pipeline.EndedAt()
	return completed && r.at.Sub(ended) > before
}

func (r *refresh) write(w io.Writer, colors text.Colors) error {
	return text.Write(w, r.pipeline, r.at, colors)
}

func (r *refresh) writeWithResult(w io.Writer, colors text.Colors) error {
	if err := r.write(w, colors); err != nil {
		return err
	}
	return text.WriteResult(w, r.pipeline, colors)
}
