package github

import (
	"net/http"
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
	return s.last.Refusal(s.unusedShare, now)
}

func (s *RateLimitStop) read(response *http.Response) {
	rateLimit, found := rateLimitOf(response)
	if !found {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = rateLimit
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
	if err == nil {
		t.stop.read(response)
	}
	return response, err
}
