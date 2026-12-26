// Package finder turns a song's details into a short list of candidates.
package finder

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/lavalink"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	maxCandidates = 5
	// Room kept for ordinary YouTube, which has songs YouTube Music lacks.
	maxFromMusic = 3

	// A search normally takes under a second. After a quiet spell the first one can
	// hang on a connection that has gone dead, while a second one goes through.
	secondTryAfter = 1500 * time.Millisecond
	maxTries       = 2
)

// Catalogues searches YouTube Music and YouTube.
type Catalogues interface {
	Search(ctx context.Context, catalogue lavalink.Catalogue, text string) ([]song.Candidate, error)
}

// Backup searches when the catalogues can't.
type Backup interface {
	Search(ctx context.Context, text string) ([]song.Candidate, error)
}

// Finder looks for songs.
type Finder struct {
	catalogues Catalogues
	backup     Backup
}

// New makes a finder.
func New(catalogues Catalogues, backup Backup) *Finder {
	return &Finder{catalogues: catalogues, backup: backup}
}

// Find returns up to five candidates, the most likely first.
func (finder *Finder) Find(ctx context.Context, query song.Query, places song.Places) ([]song.Candidate, error) {
	text := query.SearchText()
	if places == song.MusicOnly {
		found, err := finder.search(ctx, lavalink.YouTubeMusic, text)
		return merge(found, nil), err
	}
	return finder.findEverywhere(ctx, text)
}

func (finder *Finder) findEverywhere(ctx context.Context, text string) ([]song.Candidate, error) {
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
// first answer that arrives.
func (finder *Finder) search(ctx context.Context, catalogue lavalink.Catalogue, text string) ([]song.Candidate, error) {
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
