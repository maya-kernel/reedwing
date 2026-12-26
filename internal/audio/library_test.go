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

	"github.com/maya-kernel/reedwing/internal/song"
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

func songOf(marker byte) []byte {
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
		File:     &fakeSource{openErr: errors.New("there is no such file")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(library.Close)
	return library
}

func onYouTube(videoID string) song.Address {
	return song.Address{Place: song.YouTube, ID: videoID}
}

func play(t *testing.T, library *Library, videoID string) *Stream {
	t.Helper()
	stream, err := library.Play(t.Context(), onYouTube(videoID), song.BestSound)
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
	content := songOf('q')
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
	content := songOf('q')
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
	quickSource := &fakeSource{content: songOf('q')}
	betterSource := &fakeSource{content: songOf('b'), size: unknownSize}
	library := openLibrary(t, quickSource, betterSource, 1<<30)

	if err := library.Prepare(onYouTube(video), song.BestSound); err != nil {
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
	quickContent := songOf('q')
	gate := make(chan struct{})
	quickSource := &fakeSource{content: quickContent, size: int64(len(quickContent))}
	betterSource := &fakeSource{content: songOf('b'), size: unknownSize, gate: gate}
	library := openLibrary(t, quickSource, betterSource, 1<<30)

	if err := library.Prepare(onYouTube(video), song.BestSound); err != nil {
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
	working := &fakeSource{content: songOf('b'), size: unknownSize}
	library := openLibrary(t, broken, working, 1<<30)
	stream := play(t, library, video)
	defer stream.Close()

	read, err := io.ReadAll(stream)
	if err != nil || !bytes.Equal(read, working.content) {
		t.Fatalf("read %d bytes, error %v", len(read), err)
	}
}

func TestLongSongsSkipTheQuickSource(t *testing.T) {
	long := songOf('q')
	quickSource := &fakeSource{content: long, size: int64(len(long))}
	betterSource := &fakeSource{content: songOf('b'), size: unknownSize}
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
	content := songOf('q')
	cases := map[string]*fakeSource{
		"cut short":   {content: content, size: int64(len(content)) + 1},
		"failed late": {content: content, size: int64(len(content)) + 1, endErr: errors.New("lost")},
		"not audio":   {content: []byte("<html>please sign in</html>"), size: 27},
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			library := openLibrary(t, source, &fakeSource{openErr: errors.New("stopped")}, 1<<30)
			if stream, err := library.Play(t.Context(), onYouTube(video), song.BestSound); err == nil {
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
	content := songOf('q')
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
	source := &fakeSource{content: songOf('b'), size: unknownSize, gate: make(chan struct{})}
	library := openLibrary(t, &fakeSource{}, source, 1<<30)

	for index := range maxUnfinished {
		if err := library.Prepare(onYouTube(string(rune('a'+index))+"bcdefghijk"), song.BestSound); err != nil {
			t.Fatal(err)
		}
	}
	if err := library.Prepare(onYouTube("onetoomany0"), song.BestSound); !errors.Is(err, ErrBusy) {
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

func TestSmallSound(t *testing.T) {
	quickSource := &fakeSource{content: songOf('q')}
	smallSource := &fakeSource{content: songOf('s'), size: unknownSize}
	library, err := Open(Options{
		Folder:   filepath.Join(t.TempDir(), "audio"),
		MaxBytes: 1 << 30,
		Quick:    quickSource,
		Better:   &fakeSource{content: songOf('b'), size: unknownSize},
		Small:    smallSource,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(library.Close)

	if err := library.Prepare(onYouTube(video), song.SmallSound); err != nil {
		t.Fatal(err)
	}
	waitUntilFinished(t, library, songKey{small, video})
	for sound, want := range map[song.Sound]*fakeSource{song.SmallSound: smallSource, song.BestSound: quickSource} {
		stream, err := library.Play(t.Context(), onYouTube(video), sound)
		if err != nil {
			t.Fatal(err)
		}
		read, _ := io.ReadAll(stream)
		stream.Close()
		if !bytes.Equal(read, want.content) {
			t.Fatalf("%s played the wrong file", sound)
		}
		library.mutex.Lock()
		delete(library.downloads, songKey{quick, video})
		library.mutex.Unlock()
	}
}

func TestLessSpaceDeletesSongsAtOnce(t *testing.T) {
	content := songOf('q')
	source := &fakeSource{content: content, size: int64(len(content))}
	library := openLibrary(t, source, &fakeSource{}, 1<<30)
	stream := play(t, library, video)
	if _, err := io.ReadAll(stream); err != nil {
		t.Fatal(err)
	}
	stream.Close()
	waitUntilFinished(t, library, songKey{quick, video})

	if used := library.UsedBytes(); used != int64(len(content)) {
		t.Fatalf("uses %d bytes", used)
	}
	library.SetMaxBytes(1000)
	if used := library.UsedBytes(); used != 0 {
		t.Fatalf("still uses %d bytes", used)
	}
}

func TestASlowSongIsFetchedTheOtherWayToo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		quickSource := &stuckSource{gate: gate, content: songOf('q')}
		betterSource := &fakeSource{content: songOf('b'), size: int64(len(songOf('b')))}
		library := openLibrary(t, quickSource, betterSource, 1<<30)

		stream := play(t, library, video)
		read, err := io.ReadAll(stream)
		stream.Close()
		if err != nil || !bytes.Equal(read, songOf('b')) {
			t.Fatalf("read %d bytes, error %v", len(read), err)
		}

		// The slow one arrives after all, but this song goes on from the same file.
		close(gate)
		waitUntilFinished(t, library, songKey{quick, video})
		again := play(t, library, video)
		defer again.Close()
		if again.Version != stream.Version {
			t.Errorf("went on with %s instead of %s", again.Version, stream.Version)
		}
	})
}

// stuckSource doesn't answer before its gate opens.
type stuckSource struct {
	gate    chan struct{}
	content []byte
}

func (source *stuckSource) OpenAudio(ctx context.Context, _ string) (io.ReadCloser, int64, error) {
	select {
	case <-source.gate:
		return io.NopCloser(bytes.NewReader(source.content)), int64(len(source.content)), nil
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
}

func TestADownloadIsAnOrdinaryFile(t *testing.T) {
	library, err := Open(Options{
		Folder:    filepath.Join(t.TempDir(), "audio"),
		MaxBytes:  1 << 30,
		Better:    &fakeSource{content: songOf('b'), size: unknownSize},
		File:      &fakeSource{content: songOf('f'), size: unknownSize},
		SmallFile: &fakeSource{content: songOf('s'), size: unknownSize},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(library.Close)

	for sound, marker := range map[song.Sound]byte{song.BestSound: 'f', song.SmallSound: 's'} {
		stream, err := library.Download(t.Context(), onYouTube(video), sound)
		if err != nil {
			t.Fatal(err)
		}
		read, err := io.ReadAll(stream)
		stream.Close()
		if err != nil || !bytes.Equal(read, songOf(marker)) {
			t.Errorf("read %d bytes for %v, error %v", len(read), sound, err)
		}
	}
}

func TestADownloadWithoutAFileWaitsForTheBetterKind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		betterSource := &stuckSource{gate: gate, content: songOf('b')}
		library := openLibrary(t, &fakeSource{content: songOf('q'), size: int64(len(songOf('q')))}, betterSource, 1<<30)
		time.AfterFunc(20*time.Second, func() { close(gate) })

		stream, err := library.Download(t.Context(), onYouTube(video), song.BestSound)
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		if read, err := io.ReadAll(stream); err != nil || !bytes.Equal(read, songOf('b')) {
			t.Fatalf("read %d bytes, error %v", len(read), err)
		}
	})
}
