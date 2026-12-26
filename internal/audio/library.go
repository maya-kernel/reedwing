// Package audio fetches songs, keeps them in temporary files and lets several
// listeners read them, also while they are still arriving.
package audio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	downloadTimeout = 5 * time.Minute
	// Waiting and running together, for each kind.
	maxUnfinished = 8
)

// ErrBusy means too many songs are loading already.
var ErrBusy = errors.New("too many songs are loading")

// Source fetches a video's audio. The size is -1 when unknown.
type Source interface {
	OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error)
}

type kind string

const (
	// quick starts at once, for a song someone just tapped.
	quick kind = "quick"
	// better sounds better but takes seconds to start, for songs coming up.
	better kind = "better"
	// small starts as slowly as better, and uses less than half the data.
	small kind = "small"
)

type songKey struct {
	kind    kind
	videoID string
}

// Options configures a Library.
type Options struct {
	// Folder is emptied on start: its files are temporary.
	Folder   string
	MaxBytes int64
	Quick    Source
	Better   Source
	Small    Source
	// QuickMaxBytes is the longest song Quick can deliver whole. Longer ones come
	// from the other sources. 0 means any length.
	QuickMaxBytes int64
}

// Library owns the downloads and their files. It is safe for concurrent use.
type Library struct {
	options Options
	ctx     context.Context
	stop    context.CancelFunc
	running sync.WaitGroup
	slots   map[kind]chan struct{}
	sources map[kind]Source
	limits  map[kind]int64

	mutex     sync.Mutex
	maxBytes  int64
	downloads map[songKey]*download
	fileCount int
}

// Open prepares the folder and returns an empty library.
func Open(options Options) (*Library, error) {
	if err := os.RemoveAll(options.Folder); err != nil {
		return nil, fmt.Errorf("clear old audio: %w", err)
	}
	if err := os.MkdirAll(options.Folder, 0o700); err != nil {
		return nil, fmt.Errorf("make the audio folder: %w", err)
	}

	quickLimit := options.QuickMaxBytes
	if quickLimit == 0 {
		quickLimit = maxSongBytes
	}

	quickSlots, slowSlots := make(chan struct{}, 4), make(chan struct{}, 2)
	ctx, stop := context.WithCancel(context.Background())
	return &Library{
		options:   options,
		ctx:       ctx,
		stop:      stop,
		slots:     map[kind]chan struct{}{quick: quickSlots, better: slowSlots, small: slowSlots},
		sources:   map[kind]Source{quick: options.Quick, better: options.Better, small: options.Small},
		limits:    map[kind]int64{quick: quickLimit, better: maxSongBytes, small: maxSongBytes},
		maxBytes:  options.MaxBytes,
		downloads: map[songKey]*download{},
	}, nil
}

// Close stops every download and waits for them to end.
func (library *Library) Close() {
	library.stop()
	library.running.Wait()
}

// SetMaxBytes changes how much space the songs may use.
func (library *Library) SetMaxBytes(maxBytes int64) {
	library.mutex.Lock()
	defer library.mutex.Unlock()

	library.maxBytes = maxBytes
	library.makeRoom()
}

// UsedBytes returns how much space the songs use now.
func (library *Library) UsedBytes() int64 {
	library.mutex.Lock()
	defer library.mutex.Unlock()
	return library.usedBytes()
}

// Prepare gets a song ready before it is needed. It returns at once.
func (library *Library) Prepare(videoID string, sound song.Sound) error {
	library.mutex.Lock()
	defer library.mutex.Unlock()

	if library.downloads[songKey{quick, videoID}] != nil {
		return nil
	}
	_, err := library.findOrStart(songKey{preparedKind(sound), videoID})
	return err
}

// Play returns a song's audio once it can be read. The caller closes it.
func (library *Library) Play(ctx context.Context, videoID string, sound song.Sound) (*Stream, error) {
	key, first, err := library.choose(videoID, sound)
	if err != nil {
		return nil, err
	}
	stream, firstErr := library.stream(ctx, key, first)
	if firstErr == nil || ctx.Err() != nil {
		return stream, firstErr
	}

	backupKey := songKey{quick, videoID}
	if key.kind == quick {
		backupKey.kind = preparedKind(sound)
	}
	backup, err := library.reserve(backupKey)
	if err != nil {
		return nil, errors.Join(firstErr, err)
	}
	stream, err = library.stream(ctx, backupKey, backup)
	if err != nil {
		return nil, errors.Join(firstErr, err)
	}
	return stream, nil
}

// choose picks the file to play and reserves it. A quick file already in use wins,
// so a player asking for the next piece of a song keeps getting the same file.
func (library *Library) choose(videoID string, sound song.Sound) (songKey, *download, error) {
	library.mutex.Lock()
	defer library.mutex.Unlock()

	key := songKey{quick, videoID}
	preparedKey := songKey{preparedKind(sound), videoID}
	prepared := library.downloads[preparedKey]
	if library.downloads[key] == nil && prepared != nil && prepared.isReady() {
		key = preparedKey
	}

	chosen, err := library.findOrStart(key)
	if err != nil {
		return key, nil, err
	}
	chosen.readers++
	return key, chosen, nil
}

func (library *Library) reserve(key songKey) (*download, error) {
	library.mutex.Lock()
	defer library.mutex.Unlock()

	reserved, err := library.findOrStart(key)
	if err != nil {
		return nil, err
	}
	reserved.readers++
	return reserved, nil
}

func (library *Library) release(download *download) {
	library.mutex.Lock()
	defer library.mutex.Unlock()

	download.readers--
	download.lastUsed = time.Now()
	library.makeRoom()
}

// stream opens a reserved download, and releases it when that fails.
func (library *Library) stream(ctx context.Context, key songKey, source *download) (*Stream, error) {
	if err := source.waitUntilReady(ctx); err != nil {
		library.release(source)
		return nil, err
	}

	file, err := os.Open(source.path)
	if err != nil {
		library.release(source)
		return nil, err
	}
	return &Stream{
		ContentType: source.contentType,
		Version:     fmt.Sprintf("%s-%s-%d", key.kind, key.videoID, source.size),
		ctx:         ctx,
		download:    source,
		file:        file,
		size:        source.size,
		release:     func() { library.release(source) },
	}, nil
}

// findOrStart needs the mutex held.
func (library *Library) findOrStart(key songKey) (*download, error) {
	if existing := library.downloads[key]; existing != nil {
		existing.lastUsed = time.Now()
		return existing, nil
	}
	if library.ctx.Err() != nil {
		return nil, library.ctx.Err()
	}
	if library.countUnfinished(key.kind) >= maxUnfinished {
		return nil, ErrBusy
	}

	library.fileCount++
	path := filepath.Join(library.options.Folder, fmt.Sprintf("%d.audio", library.fileCount))
	started := newDownload(path)
	started.lastUsed = time.Now()
	library.downloads[key] = started
	library.running.Go(func() { library.fetch(key, started) })
	return started, nil
}

func (library *Library) fetch(key songKey, target *download) {
	slot := library.slots[key.kind]
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-library.ctx.Done():
		target.finish(library.ctx.Err())
		return
	}

	ctx, cancel := context.WithTimeout(library.ctx, downloadTimeout)
	defer cancel()
	err := target.run(ctx, library.sources[key.kind], key.videoID, library.limits[key.kind])

	library.mutex.Lock()
	defer library.mutex.Unlock()
	if err != nil {
		slog.Warn("could not fetch a song", "kind", key.kind, "video", key.videoID, "error", err)
		library.forget(key, target)
		return
	}
	library.makeRoom()
}

// makeRoom deletes the songs unused for longest. It needs the mutex held.
func (library *Library) makeRoom() {
	for library.usedBytes() > library.maxBytes {
		var oldestKey songKey
		var oldest *download
		for key, candidate := range library.downloads {
			if candidate.readers > 0 || !candidate.hasFinished() {
				continue
			}
			if oldest == nil || candidate.lastUsed.Before(oldest.lastUsed) {
				oldestKey, oldest = key, candidate
			}
		}

		if oldest == nil {
			return
		}
		library.forget(oldestKey, oldest)
	}
}

// forget needs the mutex held.
func (library *Library) forget(key songKey, target *download) {
	delete(library.downloads, key)
	if err := os.Remove(target.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("could not delete a temporary file", "error", err)
	}
}

// usedBytes needs the mutex held.
func (library *Library) usedBytes() int64 {
	var total int64
	for _, download := range library.downloads {
		total += download.writtenBytes()
	}
	return total
}

func (library *Library) countUnfinished(kind kind) int {
	count := 0
	for key, download := range library.downloads {
		if key.kind == kind && !download.hasFinished() {
			count++
		}
	}
	return count
}

// preparedKind is what a listener's coming songs are fetched as. A song they tap
// always starts as quick, whatever they chose: the others take seconds to start.
func preparedKind(sound song.Sound) kind {
	if sound == song.SmallSound {
		return small
	}
	return better
}
