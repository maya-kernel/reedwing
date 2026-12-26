package audio

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/maya-kernel/reedwing/internal/song"
)

const otherVideo = "ABCDEFGHIJK"

// losslessSource has the songs in it. The others aren't there.
type losslessSource map[string]*fakeSource

func (source losslessSource) OpenAudio(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	found := source[id]
	if found == nil {
		return nil, 0, ErrNotThere
	}
	return found.OpenAudio(ctx, id)
}

type lateSource struct {
	Source
	delay time.Duration
}

func (source *lateSource) OpenAudio(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	select {
	case <-time.After(source.delay):
		return source.Source.OpenAudio(ctx, id)
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
}

func flacOf(marker byte) *fakeSource {
	content := append([]byte("fLaC"), bytes.Repeat([]byte{marker}, 200_000)...)
	return &fakeSource{content: content, size: int64(len(content))}
}

func openWithLossless(t *testing.T, source Source) *Library {
	t.Helper()
	quickSong, betterSong := songOf('q'), songOf('b')
	library, err := Open(Options{
		Folder:   filepath.Join(t.TempDir(), "audio"),
		MaxBytes: 1 << 30,
		Quick:    &fakeSource{content: quickSong, size: int64(len(quickSong))},
		Better:   &fakeSource{content: betterSong, size: int64(len(betterSong))},
		Lossless: source,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(library.Close)
	return library
}

// typeOf plays a song to its end and returns the kind of sound it had.
func typeOf(t *testing.T, library *Library, videoID string, sound song.Sound) string {
	t.Helper()
	stream, err := library.Play(t.Context(), onYouTube(videoID), sound)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err := io.Copy(io.Discard, stream); err != nil {
		t.Fatal(err)
	}
	return stream.ContentType
}

func TestLosslessPlaysOnlyForThoseAllowed(t *testing.T) {
	source := flacOf('l')
	library := openWithLossless(t, losslessSource{video: source, otherVideo: source})
	if kind := typeOf(t, library, video, song.BestSound); kind != mp4Type || source.opened.Load() != 0 {
		t.Errorf("got %s after %d questions", kind, source.opened.Load())
	}
	if kind := typeOf(t, library, otherVideo, song.LosslessSound); kind != flacType {
		t.Errorf("got %s", kind)
	}
}

func TestAnotherKindPlaysWithoutALosslessOne(t *testing.T) {
	broken := &fakeSource{openErr: errors.New("signed out")}
	for name, source := range map[string]Source{"not there": losslessSource{}, "broken": broken, "none at all": nil} {
		t.Run(name, func(t *testing.T) {
			library := openWithLossless(t, source)
			if kind := typeOf(t, library, video, song.LosslessSound); kind != mp4Type {
				t.Errorf("got %s", kind)
			}
		})
	}
}

func TestASlowLosslessSongPlaysInAnotherKindUntilItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slow := &stuckSource{}
		library := openWithLossless(t, slow)
		defer library.Close()

		started := time.Now()
		if kind := typeOf(t, library, video, song.LosslessSound); kind != mp4Type {
			t.Errorf("got %s", kind)
		}
		if waited := time.Since(started); waited != losslessPatience {
			t.Errorf("waited %s", waited)
		}

		// The player asks for the next part of the song.
		started = time.Now()
		if kind := typeOf(t, library, video, song.LosslessSound); kind != mp4Type || time.Since(started) != 0 {
			t.Errorf("got %s after %s", kind, time.Since(started))
		}
	})
}

func TestALosslessSongMayTakeAWhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// It has to wait for its turn, and then to be found and opened.
		source := &lateSource{Source: flacOf('l'), delay: 6 * time.Second}
		library := openWithLossless(t, source)
		defer library.Close()
		if kind := typeOf(t, library, video, song.LosslessSound); kind != flacType {
			t.Errorf("got %s", kind)
		}
	})
}

func TestAPreparedSongIsLossless(t *testing.T) {
	library := openWithLossless(t, losslessSource{video: flacOf('l')})
	for _, videoID := range []string{video, otherVideo} {
		if err := library.Prepare(onYouTube(videoID), song.LosslessSound); err != nil {
			t.Fatal(err)
		}
	}
	waitUntilFinished(t, library, songKey{lossless, video})
	// This one isn't there in lossless, so the better kind is ready instead.
	waitUntilFinished(t, library, songKey{better, otherVideo})

	if kind := typeOf(t, library, video, song.LosslessSound); kind != flacType {
		t.Errorf("got %s", kind)
	}
	stream, err := library.Play(t.Context(), onYouTube(otherVideo), song.LosslessSound)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if content, _ := io.ReadAll(stream); !bytes.Equal(content, songOf('b')) {
		t.Error("the prepared song didn't play")
	}
}

func TestANewSongStopsLoadingTheOneNobodyHears(t *testing.T) {
	waiting := flacOf('a')
	waiting.gate = make(chan struct{})
	library := openWithLossless(t, losslessSource{video: waiting, otherVideo: flacOf('b')})
	if err := library.Prepare(onYouTube(video), song.LosslessSound); err != nil {
		t.Fatal(err)
	}
	if kind := typeOf(t, library, otherVideo, song.LosslessSound); kind != flacType {
		t.Errorf("got %s", kind)
	}
}

func TestASongSomeoneHearsGoesOnLoading(t *testing.T) {
	first := flacOf('a')
	first.gate = make(chan struct{})
	library := openWithLossless(t, losslessSource{video: first, otherVideo: flacOf('b')})
	stream, err := library.Play(t.Context(), onYouTube(video), song.LosslessSound)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	if kind := typeOf(t, library, otherVideo, song.LosslessSound); kind != flacType {
		t.Errorf("the second song got %s", kind)
	}
	close(first.gate)
	if content, err := io.ReadAll(stream); err != nil || !bytes.Equal(content, first.content) {
		t.Errorf("read %d bytes, %v", len(content), err)
	}
}
