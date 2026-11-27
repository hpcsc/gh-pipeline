package server

import "sync"

type updates struct {
	mu      sync.Mutex
	streams map[int64]map[chan struct{}]bool
	ended   bool
}

func newUpdates() *updates {
	return &updates{streams: map[int64]map[chan struct{}]bool{}}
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
