package tidal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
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

	// More than this at once can get an account blocked.
	songsAtOnce = 1

	testTimeout = 30 * time.Second
	testSearch  = "Beethoven Für Elise"
	testBytes   = 50_000
)

// Songs knows what the song in a video is called.
type Songs interface {
	Song(ctx context.Context, videoID string) (music.Song, error)
}

// match is what a video plays as.
type match struct {
	// trackID is noTrack for songs Tidal doesn't have.
	trackID int64
	// isSongOfVideo means a music video plays as the song in it.
	isSongOfVideo bool
}

const noTrack = 0

// Source finds a video's song on Tidal and fetches it as a FLAC file. It is safe for
// concurrent use.
type Source struct {
	account *Account
	server  *server
	songs   Songs
	// matches are kept by a video's id.
	matches *kept.Answers[match]
	pieces  *http.Client
	// turns are held by the songs that are being fetched.
	turns chan struct{}
}

// NewSource plays songs with an account, through hifi-api at this address.
func NewSource(account *Account, serverURL string, songs Songs) *Source {
	return &Source{
		account: account,
		server:  newServer(serverURL),
		songs:   songs,
		matches: kept.New[match](matchesLast, matchTimeout, manyMatches),
		pieces:  &http.Client{},
		turns:   make(chan struct{}, songsAtOnce),
	}
}

// OpenAudio returns audio.ErrNotThere for songs that Tidal doesn't have in lossless, and
// while nobody is signed in.
func (source *Source) OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error) {
	if !source.account.canPlay() {
		return nil, 0, audio.ErrNotThere
	}
	found, err := source.matchOf(ctx, videoID)
	if err != nil {
		return nil, 0, err
	}
	if found.trackID == noTrack {
		return nil, 0, audio.ErrNotThere
	}
	return source.open(ctx, found.trackID)
}

// PlaysSongOf says whether a music video plays as the song in it. The two aren't cut alike,
// so nothing that is known about places in the video fits then.
func (source *Source) PlaysSongOf(ctx context.Context, videoID string) bool {
	if !source.account.canPlay() {
		return false
	}
	found, err := source.matchOf(ctx, videoID)
	return err == nil && found.isSongOfVideo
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

func (source *Source) matchOf(ctx context.Context, videoID string) (match, error) {
	return source.matches.Get(ctx, videoID, func(ctx context.Context) (match, error) {
		song, err := source.songs.Song(ctx, videoID)
		if errors.Is(err, ytmusic.ErrNotFound) || err == nil && len(song.Artists) == 0 {
			// Not kept: the video may be in a list soon, and that says what it is.
			return match{}, audio.ErrNotThere
		}
		if err != nil {
			return match{}, err
		}

		tracks, err := source.search(ctx, searchText(song))
		if err != nil {
			return match{}, err
		}
		found, isFound := pick(song, tracks)
		if !isFound {
			return match{}, nil
		}
		return match{trackID: found.ID, isSongOfVideo: song.IsVideo}, nil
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

// open waits for its turn, which lasts until the song is closed.
func (source *Source) open(ctx context.Context, trackID int64) (io.ReadCloser, int64, error) {
	select {
	case source.turns <- struct{}{}:
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
	endTurn := sync.OnceFunc(func() { <-source.turns })

	song, size, err := source.fetch(ctx, trackID)
	if err != nil {
		endTurn()
		return nil, 0, err
	}
	return songInTurn{song, endTurn}, size, nil
}

type songInTurn struct {
	io.ReadCloser
	endTurn func()
}

func (song songInTurn) Close() error {
	defer song.endTurn()
	return song.ReadCloser.Close()
}

func (source *Source) fetch(ctx context.Context, trackID int64) (io.ReadCloser, int64, error) {
	song, err := source.server.manifest(ctx, trackID)
	source.account.note(err)
	if err != nil {
		return nil, 0, fmt.Errorf("get a song from Tidal: %w", err)
	}
	return openSound(ctx, source.pieces, song)
}
