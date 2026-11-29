package watch

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

const refreshEvery = 15 * time.Second

var errStopped = errors.New("the watch stopped before the pipeline ended")

type output interface {
	start()
	show(r *refresh)
	showError(last *refresh, err error, at time.Time)
	end(last *refresh) error
}

type Watch struct {
	read   func(context.Context) (pipeline.Pipeline, error)
	output output
}

func New(read func(context.Context) (pipeline.Pipeline, error), out io.Writer, errOut io.Writer) *Watch {
	return &Watch{read: read, output: plainOutput{out: out, errOut: errOut}}
}

func (w *Watch) Run(ctx context.Context) (pipeline.Pipeline, error) {
	w.output.start()
	var last *refresh
	for {
		read, err := w.read(ctx)
		at := time.Now()
		switch {
		case ctx.Err() != nil:
			return w.end(last, errStopped)
		case w.ends(err):
			return w.end(last, err)
		case err != nil:
			w.output.showError(last, err, at)
		default:
			last = &refresh{pipeline: read, at: at}
			if last.completed() {
				return w.end(last, nil)
			}
			w.output.show(last)
		}

		select {
		case <-ctx.Done():
			return w.end(last, errStopped)
		case <-time.After(refreshEvery):
		}
	}
}

func (w *Watch) ends(err error) bool {
	_, limited := errors.AsType[*github.RateLimitRefusal](err)
	return limited || errors.Is(err, github.ErrTokenRefused) || errors.Is(err, github.ErrForbidden) || errors.Is(err, github.ErrNotFound)
}

func (w *Watch) end(last *refresh, err error) (pipeline.Pipeline, error) {
	var ended pipeline.Pipeline
	if last != nil {
		ended = last.pipeline
	}
	if writeErr := w.output.end(last); writeErr != nil {
		return ended, errors.Join(err, writeErr)
	}
	return ended, err
}

type refresh struct {
	pipeline pipeline.Pipeline
	at       time.Time
}

func (r *refresh) completed() bool {
	state, found := r.pipeline.State()
	return !found || state.Completed()
}

func (r *refresh) write(w io.Writer) error {
	return text.Write(w, r.pipeline, r.at)
}

type plainOutput struct {
	out    io.Writer
	errOut io.Writer
}

var _ output = plainOutput{}

func (p plainOutput) start() {}

func (p plainOutput) show(*refresh) {}

func (p plainOutput) showError(_ *refresh, err error, at time.Time) {
	_ = text.WriteRefreshError(p.errOut, err, at, refreshEvery)
}

func (p plainOutput) end(last *refresh) error {
	if last == nil {
		return nil
	}
	return last.write(p.out)
}
