package server

import (
	"fmt"
	"net/http"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const successfulReadWithin = 10 * time.Minute

type health struct {
	store *store.Store
	reads *github.Reads
}

func newHealth(store *store.Store, reads *github.Reads) *health {
	return &health{store: store, reads: reads}
}

func (h *health) answer(w http.ResponseWriter, r *http.Request) {
	repositories, err := h.store.Repositories(r.Context())
	storeWorks := err == nil
	readsNothing := storeWorks && len(repositories) == 0
	gitHubWorks := readsNothing || h.reads.TimeSinceLastSuccess() <= successfulReadWithin

	storePart, gitHubPart := "ok", "ok"
	if !storeWorks {
		storePart = "the board cannot read its store"
	}
	if !gitHubWorks {
		gitHubPart = fmt.Sprintf("no read from GitHub succeeded in the last %d minutes", int(successfulReadWithin.Minutes()))
	}
	status := http.StatusOK
	if !storeWorks || !gitHubWorks {
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "store: %s\ngithub: %s\n", storePart, gitHubPart)
}
