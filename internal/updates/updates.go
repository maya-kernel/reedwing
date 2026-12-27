// Package updates keeps the programs that Reedwing depends on new: once a week by itself,
// and whenever the host asks for it.
package updates

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/jsonfile"
)

const (
	// By itself, Reedwing leaves out versions that others have hardly tried yet.
	minAge = 48 * time.Hour

	lookEvery       = 10 * time.Minute
	week            = 7 * 24 * time.Hour
	retryAfter      = 24 * time.Hour
	retryWhenInUse  = time.Hour
	timeoutPerPart  = 15 * time.Minute
	versionsTimeout = 2 * time.Second
)

// Result is how a part's last update ended.
type Result string

const (
	NoResult      Result = ""
	Updated       Result = "updated"
	AlreadyNewest Result = "newest"
	// TooNew means a new version is left for later.
	TooNew Result = "waiting"
	// Broken means the new version was tried, and the old one is back.
	Broken Result = "broken"
	Failed Result = "failed"
	// NotInUse means the new version can't be tried, so it isn't installed.
	NotInUse Result = "unused"
)

// Updatable is a program that can get newer versions.
type Updatable interface {
	// Version is empty when the program can't be reached.
	Version(ctx context.Context) string
	// Update installs the newest version if it works. It leaves out versions younger than
	// minAge.
	Update(ctx context.Context, minAge time.Duration) (Result, error)
}

// Part is one of the programs.
type Part struct {
	Name    string
	Program Updatable
	// IsOnlyByHand keeps it out of the weekly updates.
	IsOnlyByHand bool
}

// Options configures the updates.
type Options struct {
	// Path is the file that remembers the last check.
	Path string
	// Parts are updated in this order.
	Parts []Part
	// IsWeekly says whether the host wants weekly updates.
	IsWeekly func() bool
	// IsInUse says whether someone is listening. Weekly updates wait until nobody is.
	IsInUse func() bool
}

// State is what the admin page shows.
type State struct {
	IsRunning bool        `json:"isRunning"`
	CheckedAt time.Time   `json:"checkedAt,omitzero"`
	Parts     []PartState `json:"parts"`
}

// PartState is how one part is.
type PartState struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	IsUpdating   bool   `json:"isUpdating"`
	IsOnlyByHand bool   `json:"isOnlyByHand"`
	Result       Result `json:"result"`
}

type saved struct {
	CheckedAt time.Time         `json:"checkedAt,omitzero"`
	NextCheck time.Time         `json:"nextCheck"`
	Results   map[string]Result `json:"results"`
}

// Updates is safe for concurrent use.
type Updates struct {
	options Options
	// asked holds a wish of the host until Run gets to it.
	asked chan struct{}

	mutex     sync.Mutex
	saved     saved
	isRunning bool
	// updating is the part whose turn it is.
	updating string
}

// Open reads when the last check was. The first one comes after a week.
func Open(options Options) (*Updates, error) {
	updates := &Updates{
		options: options,
		asked:   make(chan struct{}, 1),
		saved:   saved{NextCheck: time.Now().Add(week), Results: map[string]Result{}},
	}
	if err := jsonfile.Read(options.Path, &updates.saved); err != nil {
		return nil, err
	}
	return updates, jsonfile.Write(options.Path, updates.saved)
}

// Start asks for an update of every part, unless one is running already. It returns at once.
func (updates *Updates) Start() {
	updates.mutex.Lock()
	defer updates.mutex.Unlock()
	if updates.isRunning {
		return
	}
	updates.isRunning = true
	updates.asked <- struct{}{}
}

// Run does the updates until the context ends.
func (updates *Updates) Run(ctx context.Context) {
	looks := time.NewTicker(lookEvery)
	defer looks.Stop()
	for {
		select {
		case <-updates.asked:
			updates.updateAll(ctx)
		case <-looks.C:
			if updates.beginWeekly(time.Now()) {
				updates.updateWeekly(ctx)
			}
		case <-ctx.Done():
			return
		}
	}
}

// State asks every part for its version.
func (updates *Updates) State(ctx context.Context) State {
	ctx, cancel := context.WithTimeout(ctx, versionsTimeout)
	defer cancel()
	versions := make([]string, len(updates.options.Parts))
	var asking sync.WaitGroup
	for index, part := range updates.options.Parts {
		asking.Go(func() { versions[index] = part.Program.Version(ctx) })
	}
	asking.Wait()

	updates.mutex.Lock()
	defer updates.mutex.Unlock()
	state := State{IsRunning: updates.isRunning, CheckedAt: updates.saved.CheckedAt}
	for index, part := range updates.options.Parts {
		state.Parts = append(state.Parts, PartState{
			Name:         part.Name,
			Version:      versions[index],
			IsUpdating:   updates.updating == part.Name,
			IsOnlyByHand: part.IsOnlyByHand,
			Result:       updates.saved.Results[part.Name],
		})
	}
	return state
}

// beginWeekly says whether it is time for the weekly updates, and keeps others from
// starting then.
func (updates *Updates) beginWeekly(now time.Time) bool {
	if !updates.options.IsWeekly() || updates.options.IsInUse() {
		return false
	}
	updates.mutex.Lock()
	defer updates.mutex.Unlock()
	if updates.isRunning || now.Before(updates.saved.NextCheck) {
		return false
	}
	updates.isRunning = true
	return true
}

func (updates *Updates) updateAll(ctx context.Context) {
	always := func() bool { return true }
	updates.updateParts(ctx, updates.options.Parts, 0, always)
	updates.finish(ctx, time.Now(), updates.nextPause())
}

func (updates *Updates) updateWeekly(ctx context.Context) {
	var parts []Part
	for _, part := range updates.options.Parts {
		if !part.IsOnlyByHand {
			parts = append(parts, part)
		}
	}
	isNobodyListening := func() bool { return !updates.options.IsInUse() }
	if !updates.updateParts(ctx, parts, minAge, isNobodyListening) {
		updates.finish(ctx, time.Time{}, retryWhenInUse)
		return
	}
	updates.finish(ctx, time.Now(), updates.nextPause())
}

// updateParts returns false when it had to stop halfway.
func (updates *Updates) updateParts(ctx context.Context, parts []Part, minAge time.Duration, canGoOn func() bool) bool {
	var broken, retried []Part
	for _, part := range parts {
		if ctx.Err() != nil || !canGoOn() {
			return false
		}
		switch updates.update(ctx, part, minAge) {
		case Broken:
			broken = append(broken, part)
		case Updated:
			retried = broken
		}
	}

	// A new version can fail because of another part that was still old, so those before the
	// last updated one get a second chance.
	for _, part := range retried {
		if ctx.Err() != nil || !canGoOn() {
			return false
		}
		updates.update(ctx, part, minAge)
	}
	return true
}

func (updates *Updates) update(ctx context.Context, part Part, minAge time.Duration) Result {
	updates.mutex.Lock()
	updates.updating = part.Name
	updates.mutex.Unlock()

	ctx, cancel := context.WithTimeout(ctx, timeoutPerPart)
	defer cancel()
	result, err := part.Program.Update(ctx, minAge)
	if err != nil {
		slog.Warn("could not update", "part", part.Name, "error", err)
	}

	updates.mutex.Lock()
	defer updates.mutex.Unlock()
	updates.updating = ""
	updates.saved.Results[part.Name] = result
	return result
}

// nextPause is shorter when something is left to do.
func (updates *Updates) nextPause() time.Duration {
	updates.mutex.Lock()
	defer updates.mutex.Unlock()
	for _, part := range updates.options.Parts {
		result := updates.saved.Results[part.Name]
		if !part.IsOnlyByHand && (result == TooNew || result == Failed) {
			return retryAfter
		}
	}
	return week
}

// finish remembers the check. No checkedAt means that it isn't complete.
func (updates *Updates) finish(ctx context.Context, checkedAt time.Time, pause time.Duration) {
	updates.mutex.Lock()
	defer updates.mutex.Unlock()
	updates.isRunning = false
	if ctx.Err() != nil {
		// Reedwing is stopping, so the results say nothing.
		return
	}

	if !checkedAt.IsZero() {
		updates.saved.CheckedAt = checkedAt
	}
	updates.saved.NextCheck = time.Now().Add(pause)
	if err := jsonfile.Write(updates.options.Path, updates.saved); err != nil {
		slog.Error("could not save the last check for updates", "error", err)
	}
}
