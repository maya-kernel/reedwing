// Package finder turns a song's details into a short list of candidates.
package finder

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/lavalink"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	maxCandidates = 5
	// Room kept for ordinary YouTube, which has songs YouTube Music lacks.
	maxFromMusic = 3
	// Room kept for SoundCloud, when YouTube doesn't seem to have the song.
	maxFromCloud = 2
	cloudTimeout = 7 * time.Second

	// A search normally takes under a second. After a quiet spell the first one can
	// hang on a connection that has gone dead, while a second one goes through.
	secondTryAfter = 1500 * time.Millisecond
	maxTries       = 2

	// YouTube refuses for longer when it is asked again and again.
	restAfterRefusal = 5 * time.Minute
)

var errResting = errors.New("YouTube refused a moment ago, so it is left alone")

// Catalogues searches YouTube Music and YouTube.
type Catalogues interface {
	Search(ctx context.Context, catalogue lavalink.Catalogue, text string) ([]song.Candidate, error)
}

// Searcher searches one place.
type Searcher interface {
	Search(ctx context.Context, text string) ([]song.Candidate, error)
}

// Finder looks for songs.
type Finder struct {
	catalogues Catalogues
	// backup searches YouTube when the catalogues can't.
	backup Searcher
	cloud  Searcher

	mutex        sync.Mutex
	restingUntil map[lavalink.Catalogue]time.Time
}

// New makes a finder.
func New(catalogues Catalogues, backup, cloud Searcher) *Finder {
	return &Finder{
		catalogues:   catalogues,
		backup:       backup,
		cloud:        cloud,
		restingUntil: map[lavalink.Catalogue]time.Time{},
	}
}

// Find returns up to five candidates, the most likely first. SoundCloud is only asked
// when YouTube doesn't seem to have the song.
func (finder *Finder) Find(ctx context.Context, query song.Query, places song.Places) ([]song.Candidate, error) {
	text := query.SearchText()
	if places == song.MusicOnly {
		found, err := finder.search(ctx, lavalink.YouTubeMusic, text)
		return merge(found, nil), err
	}

	found, err := finder.findOnYouTube(ctx, text)
	if slices.ContainsFunc(found, func(candidate song.Candidate) bool {
		return query.Fits(candidate.Title, []string{candidate.Artist}, candidate.DurationMs)
	}) {
		return found, nil
	}
	return finder.addFromCloud(ctx, query, found, err)
}

// addFromCloud keeps what YouTube gave: the player may still recognise the song there.
func (finder *Finder) addFromCloud(
	ctx context.Context, query song.Query, found []song.Candidate, youTubeErr error,
) ([]song.Candidate, error) {
	ctx, cancel := context.WithTimeout(ctx, cloudTimeout)
	defer cancel()
	tracks, cloudErr := finder.cloud.Search(ctx, query.SearchText())
	if cloudErr != nil {
		if youTubeErr != nil {
			return nil, errors.Join(youTubeErr, cloudErr)
		}
		slog.Warn("could not search SoundCloud", "error", cloudErr)
		return found, nil
	}

	tracks = slices.DeleteFunc(tracks, func(track song.Candidate) bool {
		return !query.Fits(track.Title, []string{track.Artist}, track.DurationMs)
	})
	if len(tracks) == 0 {
		return found, youTubeErr
	}
	tracks = tracks[:min(len(tracks), maxFromCloud)]
	found = found[:min(len(found), maxCandidates-len(tracks))]
	return append(found, tracks...), nil
}

func (finder *Finder) findOnYouTube(ctx context.Context, text string) ([]song.Candidate, error) {
	var music, videos []song.Candidate
	var musicErr, videosErr error

	var searches sync.WaitGroup
	searches.Go(func() {
		music, musicErr = finder.search(ctx, lavalink.YouTubeMusic, text)
	})
	searches.Go(func() {
		videos, videosErr = finder.search(ctx, lavalink.YouTube, text)
	})
	searches.Wait()

	if found := merge(music, videos); len(found) > 0 {
		return found, nil
	}

	found, backupErr := finder.backup.Search(ctx, text)
	if backupErr != nil {
		return nil, errors.Join(musicErr, videosErr, backupErr)
	}
	return merge(nil, found), nil
}

// search asks a catalogue again when it fails or takes too long, and returns the
// first answer that arrives. After a refusal it is left alone for a while.
func (finder *Finder) search(ctx context.Context, catalogue lavalink.Catalogue, text string) ([]song.Candidate, error) {
	if finder.isResting(catalogue) {
		return nil, errResting
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	type reply struct {
		found []song.Candidate
		err   error
	}
	replies := make(chan reply, maxTries)
	try := func() {
		found, err := finder.catalogues.Search(ctx, catalogue, text)
		replies <- reply{found, err}
	}

	go try()
	tries := 1
	var failures []error
	slow := time.After(secondTryAfter)
	for {
		select {
		case answer := <-replies:
			if answer.err == nil {
				return answer.found, nil
			}
			failures = append(failures, answer.err)
			if len(failures) == maxTries {
				if errors.Is(answer.err, lavalink.ErrNoAnswer) {
					finder.rest(catalogue)
				}
				return nil, errors.Join(failures...)
			}
		case <-slow:
		}

		if tries < maxTries {
			tries++
			go try()
		}
	}
}

func (finder *Finder) isResting(catalogue lavalink.Catalogue) bool {
	finder.mutex.Lock()
	defer finder.mutex.Unlock()
	return time.Now().Before(finder.restingUntil[catalogue])
}

func (finder *Finder) rest(catalogue lavalink.Catalogue) {
	finder.mutex.Lock()
	defer finder.mutex.Unlock()
	finder.restingUntil[catalogue] = time.Now().Add(restAfterRefusal)
	slog.Warn("YouTube refuses to search, so it is left alone for a while", "catalogue", catalogue)
}

func merge(music, videos []song.Candidate) []song.Candidate {
	reserved := min(len(videos), maxCandidates-maxFromMusic)
	fromMusic := min(len(music), maxCandidates-reserved)

	found := make([]song.Candidate, 0, maxCandidates)
	seen := map[string]bool{}
	for _, candidate := range append(append([]song.Candidate{}, music[:fromMusic]...), videos...) {
		if len(found) == maxCandidates {
			break
		}
		if !seen[candidate.ID] {
			seen[candidate.ID] = true
			found = append(found, candidate)
		}
	}
	return found
}
