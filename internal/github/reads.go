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
	lastReadAt    time.Time
	lastSuccessAt time.Time
	failing       bool
	refusal       *RateLimitRefusal
	failures      int
}

func NewReads(changed func()) *Reads {
	startedAt := time.Now()
	return &Reads{changed: changed, boardStartedAt: startedAt, lastReadAt: startedAt}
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
	if !r.failing && r.refusal == nil {
		return ReadProblem{}, false
	}
	problem := ReadProblem{LastSuccessAt: r.lastSuccessAt, BoardStartedAt: r.boardStartedAt}
	if r.refusal != nil {
		refusal := *r.refusal
		problem.Refusal = &refusal
	}
	return problem, true
}

func (r *Reads) RecordRefusal(refusal *RateLimitRefusal) {
	r.mu.Lock()
	refusalStarts := time.Now().Before(refusal.Until) && (r.refusal == nil || refusal.Until.After(r.refusal.Until))
	if refusalStarts {
		kept := *refusal
		r.refusal = &kept
	}
	r.mu.Unlock()
	if refusalStarts {
		r.changed()
	}
}

func (r *Reads) LastReadAt() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastReadAt
}

func (r *Reads) FailureCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failures
}

func (r *Reads) TimeSinceLastSuccess() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lastSuccessAt.IsZero() {
		return time.Since(r.boardStartedAt)
	}
	return time.Since(r.lastSuccessAt)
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
	r.lastReadAt = r.lastSuccessAt
	refusalHolds := r.refusalHoldsAt(r.lastReadAt)
	problemEnds := !refusalHolds && (r.failing || r.refusal != nil)
	r.failing = false
	if !refusalHolds {
		r.refusal = nil
	}
	r.mu.Unlock()
	if problemEnds {
		r.changed()
	}
}

func (r *Reads) recordFailure() {
	r.mu.Lock()
	r.failures++
	r.lastReadAt = time.Now()
	refusalHolds := r.refusalHoldsAt(r.lastReadAt)
	problemChanges := !refusalHolds && (r.refusal != nil || !r.failing)
	r.failing = true
	if !refusalHolds {
		r.refusal = nil
	}
	r.mu.Unlock()
	if problemChanges {
		r.changed()
	}
}

func (r *Reads) refusalHoldsAt(at time.Time) bool {
	return r.refusal != nil && at.Before(r.refusal.Until)
}

type ReadProblem struct {
	LastSuccessAt  time.Time
	BoardStartedAt time.Time
	Refusal        *RateLimitRefusal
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
