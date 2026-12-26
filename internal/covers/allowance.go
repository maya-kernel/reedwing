package covers

import (
	"sync"
	"time"
)

const (
	// YouTube refuses to answer anything for a while after about a hundred questions in a
	// row. Covers must never use up what searching and browsing need.
	maxAllowance   = 10
	allowanceEvery = 10 * time.Second
	// When YouTube answers again, that is for searching and browsing first.
	pauseAfterRefusal = time.Hour
)

// allowance lets some searches through at once, and then one every few seconds. Its
// zero value is full, and it is safe for concurrent use.
type allowance struct {
	mutex sync.Mutex
	// usedUntil is when everything taken so far has come back.
	usedUntil time.Time
}

// take says whether another search may be done, and counts it.
func (allowance *allowance) take(now time.Time) bool {
	allowance.mutex.Lock()
	defer allowance.mutex.Unlock()

	usedUntil := allowance.usedUntil
	if usedUntil.Before(now) {
		usedUntil = now
	}
	usedUntil = usedUntil.Add(allowanceEvery)
	if usedUntil.After(now.Add(maxAllowance * allowanceEvery)) {
		return false
	}
	allowance.usedUntil = usedUntil
	return true
}

// pause lets nothing through for a while, and then one search at a time.
func (allowance *allowance) pause(now time.Time) {
	allowance.mutex.Lock()
	defer allowance.mutex.Unlock()
	allowance.usedUntil = now.Add(pauseAfterRefusal + maxAllowance*allowanceEvery)
}
