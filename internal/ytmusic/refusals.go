package ytmusic

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

const (
	// YouTube refuses for longer when it is asked again and again, so each refusal in a
	// row doubles the rest.
	firstRest   = 10 * time.Minute
	longestRest = 40 * time.Minute
)

// refusals keeps questions back while YouTube refuses to answer. After a rest a single
// question tries whether it answers again. Its zero value lets everything through, and it
// is safe for concurrent use.
type refusals struct {
	mutex sync.Mutex
	// rest is how long the last rest was planned, or zero while YouTube answers.
	rest       time.Duration
	restsUntil time.Time
	// trial is closed when the question that tries is over, and nil when none does.
	trial chan struct{}
}

// begin waits until a question may be asked, and says whether it is the one that tries.
// Every question that may be asked must be reported to end.
func (refusals *refusals) begin(ctx context.Context) (isTrial bool, err error) {
	var trial <-chan struct{}
	for {
		isTrial, trial, err = refusals.enter()
		if trial == nil {
			return isTrial, err
		}

		select {
		case <-trial:
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
}

// enter returns the running trial when its result has to be waited for.
func (refusals *refusals) enter() (isTrial bool, trial <-chan struct{}, err error) {
	refusals.mutex.Lock()
	defer refusals.mutex.Unlock()

	switch {
	case refusals.rest == 0:
		return false, nil, nil
	case time.Now().Before(refusals.restsUntil):
		return false, nil, ErrRefused
	case refusals.trial != nil:
		return false, refusals.trial, nil
	default:
		refusals.trial = make(chan struct{})
		return true, nil, nil
	}
}

// end takes in how a question went. A trial that got no answer at all, for example because
// it was cancelled, decides nothing: the next question tries again.
func (refusals *refusals) end(isTrial bool, err error) {
	refusals.mutex.Lock()
	defer refusals.mutex.Unlock()

	isAnswered := err == nil || errors.Is(err, ErrNotFound)
	// Questions asked together are refused together, which counts once.
	isNewRefusal := errors.Is(err, ErrRefused) && (isTrial || refusals.rest == 0)
	switch {
	case isNewRefusal:
		refusals.startRest()
	case isTrial && isAnswered:
		refusals.rest = 0
		slog.Info("YouTube Music answers again")
	}

	if isTrial {
		close(refusals.trial)
		refusals.trial = nil
	}
}

func (refusals *refusals) startRest() {
	refusals.rest = min(max(firstRest, 2*refusals.rest), longestRest)
	refusals.restsUntil = time.Now().Add(refusals.rest)
	slog.Warn("YouTube Music refuses to answer, so it is left alone for a while", "until", refusals.restsUntil)
}
