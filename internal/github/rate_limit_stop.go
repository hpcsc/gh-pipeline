package github

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

type RateLimitStop struct {
	unusedShare float64

	mu   sync.Mutex
	last RateLimit
}

func NewRateLimitStop(unusedShare float64) *RateLimitStop {
	return &RateLimitStop{unusedShare: unusedShare}
}

func (s *RateLimitStop) Transport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return rateLimitStopTransport{base: base, stop: s}
}

func (s *RateLimitStop) refusal(now time.Time) *RateLimitRefusal {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last.callsAboveUnusedShare(s.unusedShare) > 0 || !now.Before(s.last.Reset) {
		return nil
	}
	return &RateLimitRefusal{Until: s.last.Reset, unusedShare: s.unusedShare}
}

func (s *RateLimitStop) read(header http.Header) {
	limit, limitErr := strconv.Atoi(header.Get("X-RateLimit-Limit"))
	remaining, remainingErr := strconv.Atoi(header.Get("X-RateLimit-Remaining"))
	reset, resetErr := strconv.Atoi(header.Get("X-RateLimit-Reset"))
	if limitErr != nil || remainingErr != nil || resetErr != nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = RateLimit{Limit: limit, Remaining: remaining, Reset: time.Unix(int64(reset), 0)}
}

type rateLimitStopTransport struct {
	base http.RoundTripper
	stop *RateLimitStop
}

var _ http.RoundTripper = rateLimitStopTransport{}

func (t rateLimitStopTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if refusal := t.stop.refusal(time.Now()); refusal != nil {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, refusal
	}

	response, err := t.base.RoundTrip(r)
	// GitHub gives the answer of a refused token the rate limit of a request with no token
	if err == nil && response.StatusCode != http.StatusUnauthorized {
		t.stop.read(response.Header)
	}
	return response, err
}
