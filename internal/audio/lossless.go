package audio

import (
	"context"
	"errors"
	"time"

	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	// The place lossless songs come from allows an account one song at a time.
	losslessAtOnce = 1

	// It normally starts within two seconds. After this another kind plays.
	losslessPatience = 4 * time.Second
	// Someone else's song may have to finish first, and that takes longer.
	busyPatience = time.Second

	// A song that plays keeps its kind. This long after it was last read it has ended.
	songEndsAfter = 5 * time.Minute
)

// playLossless returns nothing when the song has to play in another kind: there is no
// lossless one, it takes too long, or the other kind is playing already.
func (library *Library) playLossless(ctx context.Context, address song.Address, sound song.Sound) *Stream {
	chosen, patience := library.reserveLossless(address, sound)
	if chosen == nil {
		return nil
	}

	chosen.waitBriefly(ctx, patience)
	if ctx.Err() != nil {
		library.release(chosen)
		return nil
	}
	if !chosen.isReady() {
		library.passOver(chosen)
		return nil
	}
	stream, err := library.stream(ctx, losslessKey(address), chosen)
	if err != nil {
		return nil
	}
	return stream
}

// reserveLossless also says how long to wait for the song.
func (library *Library) reserveLossless(address song.Address, sound song.Sound) (*download, time.Duration) {
	library.mutex.Lock()
	defer library.mutex.Unlock()

	if !library.canBeLossless(address, sound) {
		return nil, 0
	}
	key := losslessKey(address)
	patience := losslessPatience
	if library.isAnotherLosslessNeeded(key) {
		patience = busyPatience
	}
	chosen, err := library.findOrStart(key)
	if err != nil {
		return nil, 0
	}
	chosen.isPassedOver = false
	chosen.readers++
	return chosen, patience
}

// isAnotherLosslessNeeded says whether someone listens to a song that is still loading.
// Songs nobody listens to make way. It needs the mutex held.
func (library *Library) isAnotherLosslessNeeded(wanted songKey) bool {
	isNeeded := false
	for key, other := range library.downloads {
		if key.kind != lossless || key == wanted || other.hasFinished() {
			continue
		}
		if other.readers > 0 {
			isNeeded = true
		} else {
			other.cancel()
		}
	}
	return isNeeded
}

// prepareLossless gets another kind ready when there is no lossless one. It needs the mutex
// held.
func (library *Library) prepareLossless(address song.Address) error {
	key := losslessKey(address)
	if library.downloads[key] != nil {
		return nil
	}
	started, err := library.findOrStart(key)
	if err != nil {
		return err
	}

	library.running.Go(func() {
		err := started.waitUntilReady(library.ctx)
		if err == nil || errors.Is(err, context.Canceled) {
			return
		}
		// What goes wrong is logged where it happens. The song is only being prepared.
		_ = library.Prepare(address, song.BestSound)
	})
	return nil
}

// canBeLossless is false while the song plays in another kind: a player must keep getting
// the same file. It needs the mutex held.
func (library *Library) canBeLossless(address song.Address, sound song.Sound) bool {
	if sound != song.LosslessSound || address.Place != song.YouTube || library.options.Lossless == nil {
		return false
	}
	if current := library.downloads[losslessKey(address)]; current != nil && !current.isPassedOver {
		return true
	}
	for _, key := range []songKey{tappedKey(address), preparedKey(address, sound)} {
		if other := library.downloads[key]; other != nil && (other.readers > 0 || time.Since(other.lastUsed) < songEndsAfter) {
			return false
		}
	}
	return true
}

func losslessKey(address song.Address) songKey {
	return songKey{lossless, address.ID}
}
