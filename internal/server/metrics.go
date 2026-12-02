package server

import (
	"fmt"
	"io"
	"iter"
	"net/http"
	"strings"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

type metrics struct {
	reads         *github.Reads
	receiver      *receiver
	rateLimits    *github.RateLimits
	rateLimitStop *github.RateLimitStop
}

func newMetricsWithGitHubApp(reads *github.Reads, receiver *receiver, rateLimits *github.RateLimits) *metrics {
	return &metrics{reads: reads, receiver: receiver, rateLimits: rateLimits}
}

func newMetricsInLocalMode(reads *github.Reads, rateLimitStop *github.RateLimitStop) *metrics {
	return &metrics{reads: reads, rateLimitStop: rateLimitStop}
}

func (m *metrics) answer(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	m.write(w, "gh_pipeline_time_since_last_successful_read_seconds", "gauge",
		"The whole seconds since the newest successful read from GitHub, or since the start of the board while no read succeeded.",
		int(m.reads.TimeSinceLastSuccess()/time.Second))
	m.write(w, "gh_pipeline_failed_reads_total", "counter",
		"The reads from GitHub that failed since the start of the board.",
		m.reads.FailureCount())
	if m.receiver != nil {
		m.write(w, "gh_pipeline_failed_webhook_deliveries_total", "counter",
			"The requests to /webhooks after the end of the setup that the board did not answer with 202, since the start of the board.",
			m.receiver.failedDeliveryCount())
	}
	if m.rateLimits != nil {
		m.writeRateLimitsOfInstallations(w)
	}
	if m.rateLimitStop != nil {
		m.writeRateLimitOfToken(w)
	}
}

func (m *metrics) writeRateLimitsOfInstallations(w io.Writer) {
	newest := m.rateLimits.Newest()
	m.writeEachInstallation(w, "gh_pipeline_rate_limit_remaining",
		"The calls that the rate limit of each installation has left until its reset, from the newest answer of GitHub.",
		newest, func(rateLimit github.RateLimit) int { return rateLimit.Remaining })
	m.writeEachInstallation(w, "gh_pipeline_rate_limit_reset_timestamp_seconds",
		"The time when the rate limit of each installation resets, in Unix seconds, from the newest answer of GitHub.",
		newest, func(rateLimit github.RateLimit) int { return int(rateLimit.Reset.Unix()) })
}

func (m *metrics) writeRateLimitOfToken(w io.Writer) {
	rateLimit, found := m.rateLimitStop.Newest()
	if !found {
		return
	}
	m.write(w, "gh_pipeline_rate_limit_remaining", "gauge",
		"The calls that the rate limit of the token of gh has left until its reset, from the newest answer of GitHub.",
		rateLimit.Remaining)
	m.write(w, "gh_pipeline_rate_limit_reset_timestamp_seconds", "gauge",
		"The time when the rate limit of the token of gh resets, in Unix seconds, from the newest answer of GitHub.",
		int(rateLimit.Reset.Unix()))
}

func (m *metrics) write(w io.Writer, name, kind, help string, value int) {
	_, _ = fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n%s %d\n", name, help, name, kind, name, value)
}

func (m *metrics) writeEachInstallation(w io.Writer, name, help string, newest iter.Seq2[int64, github.RateLimit], value func(github.RateLimit) int) {
	var lines strings.Builder
	for installationID, rateLimit := range newest {
		_, _ = fmt.Fprintf(&lines, "%s{installation=\"%d\"} %d\n", name, installationID, value(rateLimit))
	}
	if lines.Len() == 0 {
		return
	}
	_, _ = fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n%s", name, help, name, lines.String())
}
