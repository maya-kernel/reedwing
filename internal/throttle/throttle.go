// Package throttle slows down guessing.
package throttle

import (
	"sync"
	"time"
)

// Throttle allows a number of mistakes in a period of time. It counts everyone
// together: behind a proxy all visitors share one address.
type Throttle struct {
	limit    int
	period   time.Duration
	mutex    sync.Mutex
	mistakes []time.Time
}

// New allows limit mistakes per period.
func New(limit int, period time.Duration) *Throttle {
	return &Throttle{limit: limit, period: period}
}

// IsBlocked says whether to refuse the next try without looking at it.
func (throttle *Throttle) IsBlocked() bool {
	throttle.mutex.Lock()
	defer throttle.mutex.Unlock()

	throttle.forgetOld()
	return len(throttle.mistakes) >= throttle.limit
}

// Mistake counts a wrong try.
func (throttle *Throttle) Mistake() {
	throttle.mutex.Lock()
	defer throttle.mutex.Unlock()

	throttle.forgetOld()
	throttle.mistakes = append(throttle.mistakes, time.Now())
}

// forgetOld needs the mutex held.
func (throttle *Throttle) forgetOld() {
	for len(throttle.mistakes) > 0 && time.Since(throttle.mistakes[0]) >= throttle.period {
		throttle.mistakes = throttle.mistakes[1:]
	}
}
