// Package listeners counts who is listening and keeps that within a limit.
package listeners

import (
	"context"
	"sync"
	"time"
)

// Players load a song faster than it plays, so a listener counts for a while after
// the last byte.
const listeningFor = 5 * time.Minute

type listener struct {
	streams   map[int]context.CancelFunc
	lastHeard time.Time
}

// Listeners is safe for concurrent use.
type Listeners struct {
	mutex       sync.Mutex
	limit       int
	active      map[string]*listener
	streamCount int
}

// New allows up to limit links to listen at once.
func New(limit int) *Listeners {
	return &Listeners{limit: limit, active: map[string]*listener{}}
}

// Start lets a link receive a song, unless too many others are listening. The
// returned context ends when the link is stopped. Call done after the song is sent.
func (listeners *Listeners) Start(ctx context.Context, linkID string) (streamCtx context.Context, done func(), isAllowed bool) {
	listeners.mutex.Lock()
	defer listeners.mutex.Unlock()

	listeners.forgetIdle()
	current := listeners.active[linkID]
	if current == nil {
		if len(listeners.active) >= listeners.limit {
			return nil, nil, false
		}
		current = &listener{streams: map[int]context.CancelFunc{}}
		listeners.active[linkID] = current
	}

	streamCtx, cancel := context.WithCancel(ctx)
	listeners.streamCount++
	stream := listeners.streamCount
	current.streams[stream] = cancel
	return streamCtx, func() { listeners.end(current, stream) }, true
}

// Stop cuts off everything a link is receiving.
func (listeners *Listeners) Stop(linkID string) {
	listeners.mutex.Lock()
	defer listeners.mutex.Unlock()

	current := listeners.active[linkID]
	if current == nil {
		return
	}
	for _, cancel := range current.streams {
		cancel()
	}
	delete(listeners.active, linkID)
}

// Count returns how many links are listening.
func (listeners *Listeners) Count() int {
	listeners.mutex.Lock()
	defer listeners.mutex.Unlock()

	listeners.forgetIdle()
	return len(listeners.active)
}

// SetLimit applies to the next listener; nobody is cut off.
func (listeners *Listeners) SetLimit(limit int) {
	listeners.mutex.Lock()
	defer listeners.mutex.Unlock()
	listeners.limit = limit
}

func (listeners *Listeners) end(current *listener, stream int) {
	listeners.mutex.Lock()
	defer listeners.mutex.Unlock()

	current.streams[stream]()
	delete(current.streams, stream)
	current.lastHeard = time.Now()
}

// forgetIdle needs the mutex held.
func (listeners *Listeners) forgetIdle() {
	for linkID, current := range listeners.active {
		if len(current.streams) == 0 && time.Since(current.lastHeard) >= listeningFor {
			delete(listeners.active, linkID)
		}
	}
}
