// Package covers finds better pictures for videos. YouTube Music only lists a small
// still of them, while the same song mostly has a proper cover.
package covers

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maya-kernel/reedwing/internal/jsonfile"
	"github.com/maya-kernel/reedwing/internal/kept"
	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/videos"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

const (
	// A list waits this long for its covers. What takes longer is there the next time.
	patience    = 3 * time.Second
	lookTimeout = 20 * time.Second

	coversLast = 7 * 24 * time.Hour
	manyCovers = 5000

	// Every search is a question to YouTube Music, so only the start of a list gets them.
	maxListSearches = 20
	// Done together. Other questions need room too.
	maxSearches = 4
	maxChecks   = 16
)

var errTooMany = errors.New("enough covers were searched for now")

// Source is where the covers come from.
type Source interface {
	Search(ctx context.Context, text string, kind ytmusic.Kind, country string) (ytmusic.Found, error)
	LargeStill(ctx context.Context, still string) (string, error)
}

// Covers is safe for concurrent use.
type Covers struct {
	source Source
	path   string

	// Both are kept by a video's id, and hold nothing for videos without one.
	albumCovers *kept.Answers[string]
	largeStills *kept.Answers[string]

	searches  chan struct{}
	checks    chan struct{}
	allowance allowance
	// waiting are the videos that nothing could be searched for yet.
	waiting   waiting
	isChanged atomic.Bool
}

// Open makes a finder of covers. The file keeps what was found, so a restart asks
// nothing again.
func Open(source Source, path string) (*Covers, error) {
	var found map[string]kept.Kept[string]
	if err := jsonfile.Read(path, &found); err != nil {
		return nil, err
	}
	covers := &Covers{
		source:      source,
		path:        path,
		albumCovers: kept.New[string](coversLast, lookTimeout, manyCovers),
		largeStills: kept.New[string](coversLast, lookTimeout, manyCovers),
		searches:    make(chan struct{}, maxSearches),
		checks:      make(chan struct{}, maxChecks),
	}
	covers.albumCovers.Restore(found)
	return covers, nil
}

// Run slowly finds the covers that had to wait, until the context ends. They are there
// the next time somebody looks.
func (covers *Covers) Run(ctx context.Context) {
	for {
		select {
		case <-time.After(allowanceEvery):
			covers.findWaiting(ctx)
			covers.save()
		case <-ctx.Done():
			covers.save()
			return
		}
	}
}

func (covers *Covers) findWaiting(ctx context.Context) {
	next, isThere := covers.waiting.next()
	if !isThere {
		return
	}
	if _, err := covers.albumCover(ctx, next.video, next.country); mustWait(err) {
		covers.waiting.add(next)
	}
}

func (covers *Covers) save() {
	if !covers.isChanged.Swap(false) {
		return
	}
	if err := jsonfile.Write(covers.path, covers.albumCovers.All()); err != nil {
		slog.Warn("could not save the covers", "error", err)
	}
}

// Improve returns the songs with the best picture for each video: the cover of the same
// song, or else its largest still. Known are songs that came with them and may have the
// cover already.
func (covers *Covers) Improve(ctx context.Context, songs, known []music.Song, country string) []music.Song {
	if !slices.ContainsFunc(songs, hasStill) {
		return songs
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()

	withCovers := describeAll(known)
	better := slices.Clone(songs)
	searches := 0
	var looking sync.WaitGroup
	for position, video := range songs {
		if !hasStill(video) {
			continue
		}
		if cover := coverAmong(withCovers, video); cover != "" {
			better[position].ArtworkURL = cover
			continue
		}

		searches++
		maySearch := searches <= maxListSearches
		looking.Go(func() { better[position].ArtworkURL = covers.find(ctx, video, country, maySearch) })
	}
	looking.Wait()
	return better
}

func hasStill(song music.Song) bool {
	return ytmusic.IsStill(song.ArtworkURL)
}

func (covers *Covers) find(ctx context.Context, video music.Song, country string, maySearch bool) string {
	still, err := covers.largeStill(ctx, video)
	if err != nil || still == "" {
		still = video.ArtworkURL
	}
	if !maySearch {
		return still
	}

	cover, err := covers.albumCover(ctx, video, country)
	if mustWait(err) {
		covers.waiting.add(request{video, country})
	}
	if err != nil || cover == "" {
		return still
	}
	return cover
}

func (covers *Covers) largeStill(ctx context.Context, video music.Song) (string, error) {
	return covers.largeStills.Get(ctx, video.ID, func(ctx context.Context) (string, error) {
		if err := takeSlot(ctx, covers.checks); err != nil {
			return "", err
		}
		defer func() { <-covers.checks }()
		return covers.source.LargeStill(ctx, video.ArtworkURL)
	})
}

func (covers *Covers) albumCover(ctx context.Context, video music.Song, country string) (string, error) {
	return covers.albumCovers.Get(ctx, video.ID, func(ctx context.Context) (string, error) {
		if !covers.allowance.take(time.Now()) {
			return "", errTooMany
		}
		if err := takeSlot(ctx, covers.searches); err != nil {
			return "", err
		}
		defer func() { <-covers.searches }()

		found, err := covers.source.Search(ctx, videos.SearchText(video), ytmusic.Songs, country)
		if errors.Is(err, ytmusic.ErrRefused) {
			covers.allowance.pause(time.Now())
		}
		if err != nil {
			return "", err
		}
		covers.isChanged.Store(true)
		return coverAmong(describeAll(found.Songs), video), nil
	})
}

func mustWait(err error) bool {
	return errors.Is(err, errTooMany) || errors.Is(err, ytmusic.ErrRefused)
}

func takeSlot(ctx context.Context, slots chan struct{}) error {
	select {
	case slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
