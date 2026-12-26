package covers

import (
	"slices"
	"sync"

	"github.com/maya-kernel/reedwing/internal/music"
)

// About a quarter of an hour of searching. Older videos make room for newer ones.
const maxWaiting = 100

// request is a video that needs a cover.
type request struct {
	video   music.Song
	country string
}

// waiting is a queue of requests. It is safe for concurrent use.
type waiting struct {
	mutex    sync.Mutex
	requests []request
}

// add puts a video at the end, unless it waits already.
func (waiting *waiting) add(wanted request) {
	waiting.mutex.Lock()
	defer waiting.mutex.Unlock()
	if slices.ContainsFunc(waiting.requests, func(other request) bool { return other.video.ID == wanted.video.ID }) {
		return
	}
	if len(waiting.requests) >= maxWaiting {
		waiting.requests = slices.Delete(waiting.requests, 0, 1)
	}
	waiting.requests = append(waiting.requests, wanted)
}

// next takes the first one out.
func (waiting *waiting) next() (first request, isThere bool) {
	waiting.mutex.Lock()
	defer waiting.mutex.Unlock()
	if len(waiting.requests) == 0 {
		return request{}, false
	}
	first = waiting.requests[0]
	waiting.requests = slices.Delete(waiting.requests, 0, 1)
	return first, true
}
