package server

import (
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	commentEvery     = 15 * time.Second
	updateEvery      = time.Second
	lineWriteTimeout = 10 * time.Second
	updateLine       = "event: update\ndata:\n\n"
	commentLine      = ": open\n\n"
)

type updates struct {
	viewers viewers

	mu      sync.Mutex
	streams map[int64]map[chan struct{}]bool
	ended   bool
}

func newUpdates(viewers viewers) *updates {
	return &updates{viewers: viewers, streams: map[int64]map[chan struct{}]bool{}}
}

func (u *updates) serve(w http.ResponseWriter, r *http.Request) {
	repositories, message, answered := u.viewers.listOrRefuse(w, r)
	if answered {
		return
	}
	if message != "" {
		http.Error(w, message, http.StatusBadGateway)
		return
	}
	repository, found := repositories.namedBy(r)
	if !found {
		http.Error(w, noSuchRepository, http.StatusNotFound)
		return
	}

	updated, stopFollowing := u.follow(repository.ID)
	defer stopFollowing()
	stream := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	writeLine := func(line string) bool {
		if !u.viewers.canRead(r) {
			return false
		}
		_ = stream.SetWriteDeadline(time.Now().Add(lineWriteTimeout))
		_, _ = io.WriteString(w, line)
		return stream.Flush() == nil
	}

	comments := time.NewTicker(commentEvery)
	defer comments.Stop()
	mustUpdate := true
	var updatedAt time.Time
	for {
		var nextUpdate <-chan time.Time
		if mustUpdate {
			if wait := time.Until(updatedAt.Add(updateEvery)); wait > 0 {
				nextUpdate = time.After(wait)
			} else {
				if !writeLine(updateLine) {
					return
				}
				mustUpdate, updatedAt = false, time.Now()
			}
		}
		select {
		case <-r.Context().Done():
			return
		case _, open := <-updated:
			if !open {
				return
			}
			mustUpdate = true
		case <-nextUpdate:
		case <-comments.C:
			if !writeLine(commentLine) {
				return
			}
		}
	}
}

func (u *updates) send(repositoryID int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.sendTo(u.streams[repositoryID])
}

func (u *updates) sendToAll() {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, streams := range u.streams {
		u.sendTo(streams)
	}
}

// caller must hold mu
func (u *updates) sendTo(streams map[chan struct{}]bool) {
	for updated := range streams {
		select {
		case updated <- struct{}{}:
		default:
		}
	}
}

func (u *updates) follow(repositoryID int64) (<-chan struct{}, func()) {
	updated := make(chan struct{}, 1)
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.ended {
		close(updated)
		return updated, func() {}
	}
	if u.streams[repositoryID] == nil {
		u.streams[repositoryID] = map[chan struct{}]bool{}
	}
	u.streams[repositoryID][updated] = true
	return updated, func() { u.stopFollowing(repositoryID, updated) }
}

func (u *updates) stopFollowing(repositoryID int64, updated chan struct{}) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.streams[repositoryID], updated)
}

func (u *updates) endStreams() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ended = true
	for _, streams := range u.streams {
		for updated := range streams {
			close(updated)
		}
	}
	u.streams = nil
}
