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
	signIns *signIns

	mu      sync.Mutex
	streams map[int64]map[chan struct{}]bool
	ended   bool
}

func newUpdates(signIns *signIns) *updates {
	return &updates{signIns: signIns, streams: map[int64]map[chan struct{}]bool{}}
}

func (u *updates) serve(w http.ResponseWriter, r *http.Request) {
	in := signInOf(r)
	repositories, message, refused := u.signIns.listOf(r)
	if refused {
		u.signIns.end(w, in)
		u.signIns.refuse(w)
		return
	}
	if message != "" {
		http.Error(w, message, http.StatusBadGateway)
		return
	}
	repository, found := u.signIns.repositoryOf(r, repositories)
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
		if u.signIns.ended(in) || !u.signIns.canRead(r) {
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
	for updated := range u.streams[repositoryID] {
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
