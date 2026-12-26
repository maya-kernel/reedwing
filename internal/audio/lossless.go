package audio

import (
	"context"
	"errors"
	"time"

	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	// It normally starts within two seconds, and later when another song has to finish first.
	// One that isn't there says so at once. After this another kind plays.
	losslessPatience = 8 * time.Second

	// A song that plays keeps its kind. This long after it was last read it has ended.
	songEndsAfter = 5 * time.Minute
)

// playLossless returns nothing when the song has to play in another kind: there is no
// lossless one, it takes too long, or the other kind is playing already.
func (library *Library) playLossless(ctx context.Context, address song.Address, sound song.Sound) *Stream {
	chosen := library.reserveLossless(address, sound)
	if chosen == nil {
		return nil
	}

	chosen.waitBriefly(ctx, losslessPatience)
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

func (library *Library) reserveLossless(address song.Address, sound song.Sound) *download {
	library.mutex.Lock()
	defer library.mutex.Unlock()

	if !library.canBeLossless(address, sound) {
		return nil
	}
	key := losslessKey(address)
	library.stopUnheardLossless(key)
	chosen, err := library.findOrStart(key)
	if err != nil {
		return nil
	}
	chosen.isPassedOver = false
	chosen.readers++
	return chosen
}

// stopUnheardLossless lets the wanted song go before those that are only being prepared. It
// needs the mutex held.
func (library *Library) stopUnheardLossless(wanted songKey) {
	for key, other := range library.downloads {
		if key.kind == lossless && key != wanted && other.readers == 0 && !other.hasFinished() {
			other.cancel()
		}
	}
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
