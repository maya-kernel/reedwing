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

	// A quick song normally starts within a second.
	patience = 4 * time.Second
)

var (
	// ErrBusy means too many songs are loading already.
	ErrBusy = errors.New("too many songs are loading")
	// ErrNotThere means a source doesn't have a song, which is nothing unusual.
	ErrNotThere = errors.New("the source doesn't have this song")
)

// Source fetches a song's audio by the id it has where it comes from. The size is -1
// when unknown. Reading stops when the context ends.
type Source interface {
	OpenAudio(ctx context.Context, id string) (io.ReadCloser, int64, error)
}

type kind string

const (
	// quick starts at once, for a song someone just tapped.
	quick kind = "quick"
	// better sounds better but takes seconds to start, for songs coming up.
	better kind = "better"
	// small starts as slowly as better, and uses less than half the data.
	small kind = "small"
	// file is an ordinary file for keeping, and smallFile uses less data.
	file      kind = "file"
	smallFile kind = "small file"
	// cloud is the only kind there is of a song on SoundCloud.
	cloud kind = "cloud"
	// lossless is for those allowed to have it, and not every song has it.
	lossless kind = "lossless"
)

type songKey struct {
	kind kind
	id   string
}

// Options configures a Library.
type Options struct {
	// Folder is emptied on start: its files are temporary.
	Folder   string
	MaxBytes int64
	// These are for YouTube.
	Quick     Source
	Better    Source
	Small     Source
	File      Source
	SmallFile Source
	// Lossless finds the song of a YouTube video elsewhere.
	Lossless Source

	SoundCloud Source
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
		options: options,
		ctx:     ctx,
		stop:    stop,
		slots: map[kind]chan struct{}{
			quick: quickSlots, better: slowSlots, small: slowSlots, file: slowSlots, smallFile: slowSlots, cloud: slowSlots,
			// Its source knows how many may be fetched at once.
			lossless: make(chan struct{}, maxUnfinished),
		},
		sources: map[kind]Source{
			quick: options.Quick, better: options.Better, small: options.Small,
			file: options.File, smallFile: options.SmallFile, cloud: options.SoundCloud,
			lossless: options.Lossless,
		},
		limits: map[kind]int64{
			quick: quickLimit, better: maxSongBytes, small: maxSongBytes,
			file: maxSongBytes, smallFile: maxSongBytes, cloud: maxSongBytes,
			lossless: maxSongBytes,
		},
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
func (library *Library) Prepare(address song.Address, sound song.Sound) error {
	library.mutex.Lock()
	defer library.mutex.Unlock()

	if library.canBeLossless(address, sound) {
		return library.prepareLossless(address)
	}
	if library.downloads[tappedKey(address)] != nil {
		return nil
	}
	_, err := library.findOrStart(preparedKey(address, sound))
	return err
}

// Play returns a song's audio once it can be read. The caller closes it.
func (library *Library) Play(ctx context.Context, address song.Address, sound song.Sound) (*Stream, error) {
	if stream := library.playLossless(ctx, address, sound); stream != nil {
		return stream, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	key, first, err := library.choose(address, sound)
	if err != nil {
		return nil, err
	}
	return library.streamOrBackup(ctx, key, first, address, sound)
}

// Download returns a song's audio to be kept: an ordinary file, else the better or the
// quick kind. The caller closes it.
func (library *Library) Download(ctx context.Context, address song.Address, sound song.Sound) (*Stream, error) {
	fileStream, err := library.open(ctx, fileKey(address, sound))
	if err == nil || ctx.Err() != nil || address.Place == song.SoundCloud {
		return fileStream, err
	}
	slog.Warn("could not fetch a song as a file", "error", err)

	key := preparedKey(address, sound)
	chosen, err := library.reserve(key)
	if err != nil {
		return nil, err
	}
	return library.streamOrBackup(ctx, key, chosen, address, sound)
}

func (library *Library) open(ctx context.Context, key songKey) (*Stream, error) {
	reserved, err := library.reserve(key)
	if err != nil {
		return nil, err
	}
	return library.stream(ctx, key, reserved)
}

// streamOrBackup uses the other kind of a song when the chosen one fails, or when it
// should be quick and isn't.
func (library *Library) streamOrBackup(
	ctx context.Context, key songKey, chosen *download, address song.Address, sound song.Sound,
) (*Stream, error) {
	backupKey := tappedKey(address)
	if key == backupKey {
		backupKey = preparedKey(address, sound)
	}
	if key == backupKey {
		return library.stream(ctx, key, chosen)
	}

	if key.kind == quick {
		chosen.waitBriefly(ctx, patience)
	}
	if key.kind != quick || chosen.isReady() {
		stream, err := library.stream(ctx, key, chosen)
		if err == nil || ctx.Err() != nil {
			return stream, err
		}
		backup, backupErr := library.reserve(backupKey)
		if backupErr == nil {
			stream, backupErr = library.stream(ctx, backupKey, backup)
		}
		if backupErr != nil {
			return nil, errors.Join(err, backupErr)
		}
		return stream, nil
	}

	backup, err := library.reserve(backupKey)
	if err != nil {
		return library.stream(ctx, key, chosen)
	}
	if waitForEither(ctx, chosen, backup) == chosen {
		library.release(backup)
		return library.stream(ctx, key, chosen)
	}
	library.passOver(chosen)
	return library.stream(ctx, backupKey, backup)
}

// passOver releases a download that lost to its backup. Whoever plays the backup must
// keep getting it, so this one isn't chosen again while the backup is there.
func (library *Library) passOver(loser *download) {
	library.mutex.Lock()
	loser.isPassedOver = true
	library.mutex.Unlock()
	library.release(loser)
}

// choose picks the file to play and reserves it. A quick file already in use wins,
// so a player asking for the next piece of a song keeps getting the same file.
func (library *Library) choose(address song.Address, sound song.Sound) (songKey, *download, error) {
	library.mutex.Lock()
	defer library.mutex.Unlock()

	key, comingKey := tappedKey(address), preparedKey(address, sound)
	tapped, coming := library.downloads[key], library.downloads[comingKey]
	if (tapped == nil || tapped.isPassedOver) && coming != nil && coming.isReady() {
		key = comingKey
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
		Version:     fmt.Sprintf("%s-%s-%d", key.kind, key.id, source.size),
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
	ctx, cancel := context.WithCancel(library.ctx)
	started := newDownload(path)
	started.lastUsed = time.Now()
	started.cancel = cancel
	library.downloads[key] = started
	library.running.Go(func() {
		defer cancel()
		library.fetch(ctx, key, started)
	})
	return started, nil
}

func (library *Library) fetch(ctx context.Context, key songKey, target *download) {
	err := library.waitAndRun(ctx, key, target)

	library.mutex.Lock()
	defer library.mutex.Unlock()
	if err != nil {
		if !errors.Is(err, ErrNotThere) && ctx.Err() == nil {
			slog.Warn("could not fetch a song", "kind", key.kind, "id", key.id, "error", err)
		}
		library.forget(key, target)
		return
	}
	library.makeRoom()
}

func (library *Library) waitAndRun(ctx context.Context, key songKey, target *download) error {
	slot := library.slots[key.kind]
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-ctx.Done():
		target.finish(ctx.Err())
		return ctx.Err()
	}

	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	return target.run(ctx, library.sources[key.kind], key.id, library.limits[key.kind])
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

// tappedKey is what a song someone taps starts as, whatever sound they chose: the other
// kinds take seconds to start.
func tappedKey(address song.Address) songKey {
	if address.Place == song.SoundCloud {
		return songKey{cloud, address.ID}
	}
	return songKey{quick, address.ID}
}

// fileKey is what a song is fetched as to be kept.
func fileKey(address song.Address, sound song.Sound) songKey {
	switch {
	case address.Place == song.SoundCloud:
		return songKey{cloud, address.ID}
	case sound == song.SmallSound:
		return songKey{smallFile, address.ID}
	default:
		return songKey{file, address.ID}
	}
}

// preparedKey is what a listener's coming songs are fetched as.
func preparedKey(address song.Address, sound song.Sound) songKey {
	switch {
	case address.Place == song.SoundCloud:
		return songKey{cloud, address.ID}
	case sound == song.SmallSound:
		return songKey{small, address.ID}
	default:
		return songKey{better, address.ID}
	}
}
