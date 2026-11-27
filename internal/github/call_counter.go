package github

import (
	"net/http"
	"sync/atomic"
)

type callCounter struct {
	base          http.RoundTripper
	rateLimitPath string
	counted       atomic.Int64
}

var _ http.RoundTripper = (*callCounter)(nil)

func (c *callCounter) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := c.base.RoundTrip(r)
	// GitHub counts no answer of 304 and no read of GET /rate_limit against the rate limit
	if err == nil && response.StatusCode != http.StatusNotModified && r.URL.Path != c.rateLimitPath {
		c.counted.Add(1)
	}
	return response, err
}

func (c *callCounter) total() int {
	return int(c.counted.Load())
}
