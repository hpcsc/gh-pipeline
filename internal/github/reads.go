package github

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

type Reads struct {
	changed        func()
	boardStartedAt time.Time

	mu            sync.Mutex
	lastSuccessAt time.Time
	failing       bool
}

func NewReads(changed func()) *Reads {
	return &Reads{changed: changed, boardStartedAt: time.Now()}
}

func (r *Reads) Transport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return readsTransport{base: base, reads: r}
}

func (r *Reads) Problem() (ReadProblem, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.failing {
		return ReadProblem{}, false
	}
	return ReadProblem{LastSuccessAt: r.lastSuccessAt, BoardStartedAt: r.boardStartedAt}, true
}

func (r *Reads) record(request *http.Request, response *http.Response, err error) {
	if err != nil {
		if !errors.Is(request.Context().Err(), context.Canceled) {
			r.recordFailure()
		}
		return
	}
	switch status := response.StatusCode; {
	// GitHub answers 404, 409 and 422 for a branch, a commit or a repository that it does not hold
	case status < http.StatusBadRequest, status == http.StatusNotFound, status == http.StatusConflict, status == http.StatusUnprocessableEntity:
		r.recordSuccess()
	case status >= http.StatusInternalServerError:
		r.recordFailure()
	}
}

func (r *Reads) recordSuccess() {
	r.mu.Lock()
	r.lastSuccessAt = time.Now()
	problemEnds := r.failing
	r.failing = false
	r.mu.Unlock()
	if problemEnds {
		r.changed()
	}
}

func (r *Reads) recordFailure() {
	r.mu.Lock()
	problemStarts := !r.failing
	r.failing = true
	r.mu.Unlock()
	if problemStarts {
		r.changed()
	}
}

type ReadProblem struct {
	LastSuccessAt  time.Time
	BoardStartedAt time.Time
}

type readsTransport struct {
	base  http.RoundTripper
	reads *Reads
}

var _ http.RoundTripper = readsTransport{}

func (t readsTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(r)
	t.reads.record(r, response, err)
	return response, err
}
