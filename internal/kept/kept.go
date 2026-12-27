// Package kept remembers answers for a while, so the same question isn't asked twice.
package kept

import (
	"context"
	"sync"
	"time"
)

// An answer that is too old still beats none, for this long.
const oldAnswersLast = 24 * time.Hour

// Answers is safe for concurrent use. Everyone gets the same value, so nobody may
// change it.
type Answers[Value any] struct {
	lifetime time.Duration
	timeout  time.Duration
	limit    int

	briefLifetime time.Duration
	isIncomplete  func(Value) bool

	mutex   sync.Mutex
	entries map[string]*entry[Value]
}

// Kept is an answer that can go into a file.
type Kept[Value any] struct {
	Value  Value     `json:"value"`
	KeptAt time.Time `json:"keptAt"`
}

type entry[Value any] struct {
	value    Value
	hasValue bool
	keptAt   time.Time
	// asking closes when the question under way has its answer; nil when none is.
	asking chan struct{}
	err    error
}

// New keeps up to limit answers. A question may take as long as timeout.
func New[Value any](lifetime, timeout time.Duration, limit int) *Answers[Value] {
	return &Answers[Value]{
		lifetime: lifetime,
		timeout:  timeout,
		limit:    limit,
		entries:  map[string]*entry[Value]{},
	}
}

// KeepBriefly makes answers for which isIncomplete is true last only for lifetime. Call it
// before anything is asked.
func (answers *Answers[Value]) KeepBriefly(lifetime time.Duration, isIncomplete func(Value) bool) *Answers[Value] {
	answers.briefLifetime, answers.isIncomplete = lifetime, isIncomplete
	return answers
}

func (answers *Answers[Value]) isFresh(kept *entry[Value]) bool {
	lifetime := answers.lifetime
	if answers.isIncomplete != nil && answers.isIncomplete(kept.value) {
		lifetime = answers.briefLifetime
	}
	return kept.hasValue && time.Since(kept.keptAt) < lifetime
}

// Get returns the kept answer, or asks. When asking fails it returns the old answer if
// there is one. Several who want the same answer at once share one question, which goes
// on for the others when one of them leaves.
func (answers *Answers[Value]) Get(ctx context.Context, key string, ask func(context.Context) (Value, error)) (Value, error) {
	answers.mutex.Lock()
	current := answers.entries[key]
	if current == nil {
		current = &entry[Value]{}
		answers.entries[key] = current
		answers.makeRoom(key)
	}
	if answers.isFresh(current) {
		answers.mutex.Unlock()
		return current.value, nil
	}
	if current.asking == nil {
		current.asking = make(chan struct{})
		go answers.ask(context.WithoutCancel(ctx), key, current, ask)
	}
	asking := current.asking
	answers.mutex.Unlock()

	select {
	case <-asking:
	case <-ctx.Done():
		var nothing Value
		return nothing, ctx.Err()
	}

	answers.mutex.Lock()
	defer answers.mutex.Unlock()
	if current.hasValue && time.Since(current.keptAt) < answers.lifetime+oldAnswersLast {
		return current.value, nil
	}
	return current.value, current.err
}

func (answers *Answers[Value]) ask(ctx context.Context, key string, current *entry[Value], ask func(context.Context) (Value, error)) {
	ctx, cancel := context.WithTimeout(ctx, answers.timeout)
	defer cancel()
	value, err := ask(ctx)

	answers.mutex.Lock()
	defer answers.mutex.Unlock()
	current.err = err
	if err == nil {
		current.value, current.hasValue, current.keptAt = value, true, time.Now()
	} else if !current.hasValue && answers.entries[key] == current {
		delete(answers.entries, key)
	}
	close(current.asking)
	current.asking = nil
}

// All returns what is kept.
func (answers *Answers[Value]) All() map[string]Kept[Value] {
	answers.mutex.Lock()
	defer answers.mutex.Unlock()
	all := make(map[string]Kept[Value], len(answers.entries))
	for key, entry := range answers.entries {
		if entry.hasValue {
			all[key] = Kept[Value]{Value: entry.value, KeptAt: entry.keptAt}
		}
	}
	return all
}

// Restore keeps answers from before a restart. Call it before anything is asked.
func (answers *Answers[Value]) Restore(all map[string]Kept[Value]) {
	answers.mutex.Lock()
	defer answers.mutex.Unlock()
	for key, kept := range all {
		answers.entries[key] = &entry[Value]{value: kept.Value, hasValue: true, keptAt: kept.KeptAt}
	}
	answers.makeRoom("")
}

// makeRoom forgets the oldest answers, but not the one for key. It needs the mutex held.
func (answers *Answers[Value]) makeRoom(key string) {
	for len(answers.entries) > answers.limit {
		oldestKey := ""
		for candidate, entry := range answers.entries {
			if candidate == key || entry.asking != nil {
				continue
			}
			if oldestKey == "" || entry.keptAt.Before(answers.entries[oldestKey].keptAt) {
				oldestKey = candidate
			}
		}
		if oldestKey == "" {
			return
		}
		delete(answers.entries, oldestKey)
	}
}
