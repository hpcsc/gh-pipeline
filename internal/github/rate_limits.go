package github

import (
	"iter"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
)

type RateLimits struct {
	mu             sync.Mutex
	byInstallation map[int64]RateLimit
}

func NewRateLimits() *RateLimits {
	return &RateLimits{byInstallation: map[int64]RateLimit{}}
}

func (r *RateLimits) Transport(installationID int64, base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return rateLimitsTransport{base: base, rateLimits: r, installationID: installationID}
}

func (r *RateLimits) Newest() iter.Seq2[int64, RateLimit] {
	r.mu.Lock()
	newest := maps.Clone(r.byInstallation)
	r.mu.Unlock()

	return func(yield func(int64, RateLimit) bool) {
		for _, installationID := range slices.Sorted(maps.Keys(newest)) {
			if !yield(installationID, newest[installationID]) {
				return
			}
		}
	}
}

func (r *RateLimits) record(installationID int64, request *http.Request, response *http.Response) {
	if r.signedByTheApp(request) {
		return
	}
	rateLimit, found := rateLimitOf(response)
	if !found {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.byInstallation[installationID] = rateLimit
}

func (r *RateLimits) signedByTheApp(request *http.Request) bool {
	return strings.HasPrefix(request.URL.Path, "/app/")
}

type rateLimitsTransport struct {
	base           http.RoundTripper
	rateLimits     *RateLimits
	installationID int64
}

var _ http.RoundTripper = rateLimitsTransport{}

func (t rateLimitsTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(r)
	if err == nil {
		t.rateLimits.record(t.installationID, r, response)
	}
	return response, err
}
