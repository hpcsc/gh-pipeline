package server

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

type metrics struct {
	reads *github.Reads
}

func newMetrics(reads *github.Reads) *metrics {
	return &metrics{reads: reads}
}

func (m *metrics) answer(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	m.write(w, "gh_pipeline_time_since_last_successful_read_seconds", "gauge",
		"The whole seconds since the newest successful read from GitHub, or since the start of the board while no read succeeded.",
		int(m.reads.TimeSinceLastSuccess()/time.Second))
	m.write(w, "gh_pipeline_failed_reads_total", "counter",
		"The reads from GitHub that failed since the start of the board.",
		m.reads.FailureCount())
}

func (m *metrics) write(w io.Writer, name, kind, help string, value int) {
	_, _ = fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n%s %d\n", name, help, name, kind, name, value)
}
