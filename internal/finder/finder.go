// Package finder turns a song's details into a short list of candidates.
package finder

import (
	"context"
	"errors"
	"sync"

	"github.com/maya-kernel/reedwing/internal/lavalink"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	maxCandidates = 5
	// Room kept for ordinary YouTube, which has songs YouTube Music lacks.
	maxFromMusic = 3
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
func (finder *Finder) Find(ctx context.Context, query song.Query) ([]song.Candidate, error) {
	text := query.SearchText()
	var music, videos []song.Candidate
	var musicErr, videosErr error

	var searches sync.WaitGroup
	searches.Go(func() {
		music, musicErr = finder.catalogues.Search(ctx, lavalink.YouTubeMusic, text)
	})
	searches.Go(func() {
		videos, videosErr = finder.catalogues.Search(ctx, lavalink.YouTube, text)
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
