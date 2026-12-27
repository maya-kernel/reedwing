package throttle

import (
	"maps"
	"sync"
	"time"
)

// maxVisitors keeps a flood from many addresses from filling the memory.
const maxVisitors = 10_000

// Visitors allows each visitor a number of tries in a period of time. One visitor's tries never
// use up another's. It is safe for concurrent use.
type Visitors struct {
	limit  int
	period time.Duration

	mutex sync.Mutex
	tries map[string]visitorTries
}

type visitorTries struct {
	count  int
	ending time.Time
}

// NewVisitors allows limit tries per period and visitor.
func NewVisitors(limit int, period time.Duration) *Visitors {
	return &Visitors{limit: limit, period: period, tries: map[string]visitorTries{}}
}

// Try counts a try and returns how long the visitor has to wait, or 0 when the try is allowed.
func (visitors *Visitors) Try(visitor string) (wait time.Duration) {
	visitors.mutex.Lock()
	defer visitors.mutex.Unlock()

	tries, isKnown := visitors.tries[visitor]
	if !isKnown || !time.Now().Before(tries.ending) {
		if !isKnown {
			visitors.makeRoom()
		}
		tries = visitorTries{ending: time.Now().Add(visitors.period)}
	}
	if tries.count >= visitors.limit {
		return time.Until(tries.ending)
	}
	tries.count++
	visitors.tries[visitor] = tries
	return 0
}

// Forget lets a visitor start over, after a try that was right.
func (visitors *Visitors) Forget(visitor string) {
	visitors.mutex.Lock()
	defer visitors.mutex.Unlock()
	delete(visitors.tries, visitor)
}

// makeRoom needs the mutex held. When too few periods are over, anyone is forgotten: refusing
// newcomers instead would let a flood lock the host out. Half goes at once, so a flood doesn't
// cause this work for each of its visitors.
func (visitors *Visitors) makeRoom() {
	if len(visitors.tries) < maxVisitors {
		return
	}
	now := time.Now()
	maps.DeleteFunc(visitors.tries, func(_ string, tries visitorTries) bool { return !now.Before(tries.ending) })
	for visitor := range visitors.tries {
		if len(visitors.tries) <= maxVisitors/2 {
			return
		}
		delete(visitors.tries, visitor)
	}
}
