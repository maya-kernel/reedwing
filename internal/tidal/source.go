package tidal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/kept"
	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

const (
	matchesLast  = 24 * time.Hour
	matchTimeout = 20 * time.Second
	manyMatches  = 5000

	// noTrack is kept for songs Tidal doesn't have.
	noTrack = 0

	testTimeout = 30 * time.Second
	testSearch  = "Beethoven Für Elise"
	testBytes   = 50_000
)

// Songs knows what the song in a video is called.
type Songs interface {
	Song(ctx context.Context, videoID string) (music.Song, error)
}

// Source finds a video's song on Tidal and fetches it as a FLAC file. It is safe for
// concurrent use.
type Source struct {
	account *Account
	server  *server
	songs   Songs
	// matches are kept by a video's id.
	matches *kept.Answers[int64]
	pieces  *http.Client
}

// NewSource plays songs with an account, through hifi-api at this address.
func NewSource(account *Account, serverURL string, songs Songs) *Source {
	return &Source{
		account: account,
		server:  newServer(serverURL),
		songs:   songs,
		matches: kept.New[int64](matchesLast, matchTimeout, manyMatches),
		pieces:  &http.Client{},
	}
}

// OpenAudio returns audio.ErrNotThere for songs that Tidal doesn't have in lossless, and
// while nobody is signed in.
func (source *Source) OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error) {
	if !source.account.canPlay() {
		return nil, 0, audio.ErrNotThere
	}
	trackID, err := source.trackOf(ctx, videoID)
	if err != nil {
		return nil, 0, err
	}
	if trackID == noTrack {
		return nil, 0, audio.ErrNotThere
	}
	return source.open(ctx, trackID)
}

// PlayTestSong finds out whether the account plays songs in lossless.
func (source *Source) PlayTestSong(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	tracks, err := source.search(ctx, testSearch)
	if err != nil {
		return err
	}
	for _, track := range tracks {
		if !track.isPlayable() {
			continue
		}
		song, _, err := source.open(ctx, track.ID)
		if err != nil {
			return err
		}
		defer song.Close()
		_, err = io.CopyN(io.Discard, song, testBytes)
		return err
	}
	return fmt.Errorf("the test song: %w", audio.ErrNotThere)
}

func (source *Source) trackOf(ctx context.Context, videoID string) (int64, error) {
	return source.matches.Get(ctx, videoID, func(ctx context.Context) (int64, error) {
		song, err := source.songs.Song(ctx, videoID)
		if errors.Is(err, ytmusic.ErrNotFound) || err == nil && (song.IsVideo || len(song.Artists) == 0) {
			return noTrack, nil
		}
		if err != nil {
			return noTrack, err
		}

		tracks, err := source.search(ctx, searchText(song))
		if err != nil {
			return noTrack, err
		}
		found, _ := pick(song, tracks)
		return found.ID, nil
	})
}

func (source *Source) search(ctx context.Context, text string) ([]track, error) {
	tracks, err := source.server.search(ctx, text)
	if err != nil {
		source.account.note(err)
		return nil, fmt.Errorf("search Tidal: %w", err)
	}
	return tracks, nil
}

func (source *Source) open(ctx context.Context, trackID int64) (io.ReadCloser, int64, error) {
	song, err := source.server.manifest(ctx, trackID)
	source.account.note(err)
	if err != nil {
		return nil, 0, fmt.Errorf("get a song from Tidal: %w", err)
	}
	return openSound(ctx, source.pieces, song)
}
