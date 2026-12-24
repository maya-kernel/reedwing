package audio

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const video = "abcdefghijk"

// fakeSource sends content, pausing halfway until the gate opens.
type fakeSource struct {
	content []byte
	size    int64
	gate    chan struct{}
	openErr error
	endErr  error
	opened  atomic.Int32
}

func (source *fakeSource) OpenAudio(ctx context.Context, _ string) (io.ReadCloser, int64, error) {
	source.opened.Add(1)
	if source.openErr != nil {
		return nil, 0, source.openErr
	}

	reader, writer := io.Pipe()
	go func() {
		half := len(source.content) / 2
		writer.Write(source.content[:half])
		if source.gate != nil {
			select {
			case <-source.gate:
			case <-ctx.Done():
				writer.CloseWithError(ctx.Err())
				return
			}
		}
		writer.Write(source.content[half:])
		writer.CloseWithError(source.endErr)
	}()
	return reader, source.size, nil
}

func song(marker byte) []byte {
	content := append([]byte{0, 0, 0, 24}, []byte("ftypmp42")...)
	return append(content, bytes.Repeat([]byte{marker}, 200_000)...)
}

func openLibrary(t *testing.T, quickSource, betterSource Source, maxBytes int64) *Library {
	t.Helper()
	library, err := Open(Options{
		Folder:   filepath.Join(t.TempDir(), "audio"),
		MaxBytes: maxBytes,
		Quick:    quickSource,
		Better:   betterSource,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(library.Close)
	return library
}

func play(t *testing.T, library *Library, videoID string) *Stream {
	t.Helper()
	stream, err := library.Play(t.Context(), videoID)
	if err != nil {
		t.Fatal(err)
	}
	return stream
}

func waitUntilFinished(t *testing.T, library *Library, key songKey) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		library.mutex.Lock()
		found := library.downloads[key]
		library.mutex.Unlock()
		if found != nil && found.hasFinished() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the song never finished loading")
}

func TestJumpingAheadWaitsForTheSong(t *testing.T) {
	content := song('q')
	source := &fakeSource{content: content, size: int64(len(content)), gate: make(chan struct{})}
	library := openLibrary(t, source, &fakeSource{openErr: errors.New("unused")}, 1<<30)
	stream := play(t, library, video)
	defer stream.Close()

	if _, err := stream.Seek(-10, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	ending := make(chan []byte)
	go func() {
		read, _ := io.ReadAll(stream)
		ending <- read
	}()

	select {
	case <-ending:
		t.Fatal("read a part that hasn't arrived")
	case <-time.After(50 * time.Millisecond):
	}
	close(source.gate)
	if read := <-ending; !bytes.Equal(read, content[len(content)-10:]) {
		t.Fatalf("read %q", read)
	}
}

func TestListenersShareOneDownload(t *testing.T) {
	content := song('q')
	source := &fakeSource{content: content, size: int64(len(content))}
	library := openLibrary(t, source, &fakeSource{}, 1<<30)

	for range 3 {
		stream := play(t, library, video)
		read, err := io.ReadAll(stream)
		if err != nil || !bytes.Equal(read, content) {
			t.Fatalf("read %d bytes, error %v", len(read), err)
		}
		stream.Close()
	}
	if count := source.opened.Load(); count != 1 {
		t.Fatalf("fetched %d times", count)
	}
}

func TestPreparedSongPlaysTheBetterFile(t *testing.T) {
	quickSource := &fakeSource{content: song('q')}
	betterSource := &fakeSource{content: song('b'), size: unknownSize}
	library := openLibrary(t, quickSource, betterSource, 1<<30)

	if err := library.Prepare(video); err != nil {
		t.Fatal(err)
	}
	waitUntilFinished(t, library, songKey{better, video})
	stream := play(t, library, video)
	defer stream.Close()

	read, err := io.ReadAll(stream)
	if err != nil || !bytes.Equal(read, betterSource.content) {
		t.Fatalf("read %d bytes, error %v", len(read), err)
	}
	if quickSource.opened.Load() != 0 {
		t.Fatal("fetched the quick file too")
	}
}

func TestPlayingKeepsItsFileWhenABetterOneArrives(t *testing.T) {
	quickContent := song('q')
	gate := make(chan struct{})
	quickSource := &fakeSource{content: quickContent, size: int64(len(quickContent))}
	betterSource := &fakeSource{content: song('b'), size: unknownSize, gate: gate}
	library := openLibrary(t, quickSource, betterSource, 1<<30)

	if err := library.Prepare(video); err != nil {
		t.Fatal(err)
	}
	first := play(t, library, video)
	defer first.Close()
	close(gate)
	waitUntilFinished(t, library, songKey{better, video})
	second := play(t, library, video)
	defer second.Close()

	if first.Version != second.Version {
		t.Fatalf("switched from %s to %s", first.Version, second.Version)
	}
}

func TestBackupPlaysWhenTheFirstSourceFails(t *testing.T) {
	broken := &fakeSource{openErr: errors.New("stopped")}
	working := &fakeSource{content: song('b'), size: unknownSize}
	library := openLibrary(t, broken, working, 1<<30)
	stream := play(t, library, video)
	defer stream.Close()

	read, err := io.ReadAll(stream)
	if err != nil || !bytes.Equal(read, working.content) {
		t.Fatalf("read %d bytes, error %v", len(read), err)
	}
}

func TestLongSongsSkipTheQuickSource(t *testing.T) {
	long := song('q')
	quickSource := &fakeSource{content: long, size: int64(len(long))}
	betterSource := &fakeSource{content: song('b'), size: unknownSize}
	library, err := Open(Options{
		Folder:        filepath.Join(t.TempDir(), "audio"),
		MaxBytes:      1 << 30,
		Quick:         quickSource,
		Better:        betterSource,
		QuickMaxBytes: int64(len(long)) - 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(library.Close)
	stream := play(t, library, video)
	defer stream.Close()

	read, err := io.ReadAll(stream)
	if err != nil || !bytes.Equal(read, betterSource.content) {
		t.Fatalf("read %d bytes, error %v", len(read), err)
	}
}

func TestBrokenSongsAreNotKept(t *testing.T) {
	content := song('q')
	cases := map[string]*fakeSource{
		"cut short":   {content: content, size: int64(len(content)) + 1},
		"failed late": {content: content, size: int64(len(content)) + 1, endErr: errors.New("lost")},
		"not audio":   {content: []byte("<html>please sign in</html>"), size: 27},
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			library := openLibrary(t, source, &fakeSource{openErr: errors.New("stopped")}, 1<<30)
			if stream, err := library.Play(t.Context(), video); err == nil {
				if _, err := io.ReadAll(stream); err == nil {
					t.Error("played a broken song without an error")
				}
				stream.Close()
			}

			library.Close()
			if len(library.downloads) != 0 {
				t.Errorf("kept %d broken songs", len(library.downloads))
			}
		})
	}
}

func TestOldSongsMakeRoomButPlayingOnesStay(t *testing.T) {
	content := song('q')
	size := int64(len(content))
	library := openLibrary(t, &fakeSource{content: content, size: size}, &fakeSource{}, size+1)

	playing := play(t, library, "playing0000")
	defer playing.Close()
	waitUntilFinished(t, library, songKey{quick, "playing0000"})
	other := play(t, library, "other000000")
	waitUntilFinished(t, library, songKey{quick, "other000000"})
	other.Close()

	library.mutex.Lock()
	defer library.mutex.Unlock()
	if library.downloads[songKey{quick, "playing0000"}] == nil {
		t.Error("deleted the song being played")
	}
	if library.downloads[songKey{quick, "other000000"}] != nil {
		t.Error("kept more than allowed")
	}
}

func TestTooManySongsAtOnceIsRefused(t *testing.T) {
	source := &fakeSource{content: song('b'), size: unknownSize, gate: make(chan struct{})}
	library := openLibrary(t, &fakeSource{}, source, 1<<30)

	for index := range maxUnfinished {
		if err := library.Prepare(string(rune('a'+index)) + "bcdefghijk"); err != nil {
			t.Fatal(err)
		}
	}
	if err := library.Prepare("onetoomany0"); !errors.Is(err, ErrBusy) {
		t.Fatalf("got %v", err)
	}
}

func TestLeavingStopsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		waiting := newDownload("unused")
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() {
			_, err := waiting.waitForByte(ctx, 0)
			result <- err
		}()

		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
}
