package server

// testing/synctest stops its fake clock while a goroutine waits on a sync.Mutex, and SQLite waits on that clock for its write lock
type channelMutex chan struct{}

func (m channelMutex) lock() {
	m <- struct{}{}
}

func (m channelMutex) unlock() {
	<-m
}
