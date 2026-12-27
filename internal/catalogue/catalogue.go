// Package catalogue answers questions about music. It keeps the answers for a while and
// shares them between everyone, so YouTube is asked as little as possible.
package catalogue

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/maya-kernel/reedwing/internal/covers"
	"github.com/maya-kernel/reedwing/internal/kept"
	"github.com/maya-kernel/reedwing/internal/listed"
	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/song"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

const (
	searchesLast = time.Hour
	chartsLast   = 3 * time.Hour
	pagesLast    = 12 * time.Hour
	// Something that should be there was missing.
	incompleteLasts = 15 * time.Minute

	answerTimeout = 20 * time.Second
	importTimeout = 90 * time.Second

	manyAnswers = 500
	someAnswers = 100

	// The longest list a page shows, and the longest one that can be imported.
	maxPageSongs   = 500
	maxImportSongs = 5000
)

// ErrQuestion means a question doesn't name anything.
var ErrQuestion = errors.New("this doesn't name a song")

// Catalogue is safe for concurrent use.
type Catalogue struct {
	source *ytmusic.Client
	covers *covers.Covers
	listed *listed.Songs

	searches    *kept.Answers[ytmusic.Found]
	suggestions *kept.Answers[[]string]
	artists     *kept.Answers[music.ArtistPage]
	albums      *kept.Answers[music.AlbumPage]
	playlists   *kept.Answers[music.PlaylistPage]
	imports     *kept.Answers[music.PlaylistPage]
	radios      *kept.Answers[[]music.Song]
	charts      *kept.Answers[ytmusic.Charts]
	releases    *kept.Answers[ytmusic.Releases]
	moods       *kept.Answers[ytmusic.Moods]
	moodPages   *kept.Answers[ytmusic.MoodPage]
	lyrics      *kept.Answers[Lyrics]
	podcasts    *kept.Answers[music.PodcastPage]
	popular     *kept.Answers[[]music.Podcast]
}

// New makes a catalogue.
func New(source *ytmusic.Client, covers *covers.Covers, listed *listed.Songs) *Catalogue {
	return &Catalogue{
		source:      source,
		covers:      covers,
		listed:      listed,
		searches:    kept.New[ytmusic.Found](searchesLast, answerTimeout, manyAnswers),
		suggestions: kept.New[[]string](searchesLast, answerTimeout, manyAnswers),
		artists:     kept.New[music.ArtistPage](pagesLast, answerTimeout, manyAnswers),
		albums:      kept.New[music.AlbumPage](pagesLast, answerTimeout, manyAnswers),
		playlists:   kept.New[music.PlaylistPage](chartsLast, answerTimeout, someAnswers),
		imports:     kept.New[music.PlaylistPage](time.Minute, importTimeout, 5),
		radios:      kept.New[[]music.Song](searchesLast, answerTimeout, manyAnswers),
		charts:      kept.New[ytmusic.Charts](chartsLast, answerTimeout, someAnswers),
		releases:    kept.New[ytmusic.Releases](chartsLast, answerTimeout, someAnswers),
		moods:       kept.New[ytmusic.Moods](pagesLast, answerTimeout, someAnswers).KeepBriefly(incompleteLasts, lacksDecades),
		moodPages:   kept.New[ytmusic.MoodPage](pagesLast, answerTimeout, someAnswers),
		lyrics:      kept.New[Lyrics](pagesLast, answerTimeout, manyAnswers),
		podcasts:    kept.New[music.PodcastPage](searchesLast, answerTimeout, someAnswers),
		popular:     kept.New[[]music.Podcast](pagesLast, answerTimeout, someAnswers),
	}
}

// Search looks for text.
func (catalogue *Catalogue) Search(ctx context.Context, text string, kind ytmusic.Kind, country string) (ytmusic.Found, error) {
	text = tidy(text)
	key := join(text, string(kind), country)
	found, err := catalogue.searches.Get(ctx, key, func(ctx context.Context) (ytmusic.Found, error) {
		return catalogue.source.Search(ctx, text, kind, country)
	})
	found.Songs = catalogue.show(ctx, found.Songs, found.Songs, country)
	found.Videos = catalogue.show(ctx, found.Videos, found.Songs, country)
	return found, err
}

// Suggest completes what someone has typed so far.
func (catalogue *Catalogue) Suggest(ctx context.Context, text, country string) ([]string, error) {
	text = tidy(text)
	return catalogue.suggestions.Get(ctx, join(text, country), func(ctx context.Context) ([]string, error) {
		return catalogue.source.Suggest(ctx, text, country)
	})
}

// Artist returns an artist's page.
func (catalogue *Catalogue) Artist(ctx context.Context, id, country string) (music.ArtistPage, error) {
	page, err := catalogue.artists.Get(ctx, join(id, country), func(ctx context.Context) (music.ArtistPage, error) {
		return catalogue.source.Artist(ctx, id, country)
	})
	page.Songs = catalogue.show(ctx, page.Songs, page.Songs, country)
	page.Videos = catalogue.show(ctx, page.Videos, page.Songs, country)
	return page, err
}

// Album returns a release with its songs.
func (catalogue *Catalogue) Album(ctx context.Context, id, country string) (music.AlbumPage, error) {
	page, err := catalogue.albums.Get(ctx, join(id, country), func(ctx context.Context) (music.AlbumPage, error) {
		return catalogue.source.Album(ctx, id, country)
	})
	page.Songs = catalogue.show(ctx, page.Songs, page.Songs, country)
	return page, err
}

// Playlist returns a playlist with the songs a page shows.
func (catalogue *Catalogue) Playlist(ctx context.Context, id, country string) (music.PlaylistPage, error) {
	page, err := catalogue.playlists.Get(ctx, join(id, country), func(ctx context.Context) (music.PlaylistPage, error) {
		return catalogue.source.Playlist(ctx, id, country, maxPageSongs)
	})
	page.Songs = catalogue.show(ctx, page.Songs, page.Songs, country)
	return page, err
}

// Moods returns the tiles that open playlists.
func (catalogue *Catalogue) Moods(ctx context.Context, country, language string) (ytmusic.Moods, error) {
	return catalogue.moods.Get(ctx, join(country, language), func(ctx context.Context) (ytmusic.Moods, error) {
		return catalogue.source.Moods(ctx, country, language)
	})
}

// lacksDecades is true when YouTube left them out, which it does now and then.
func lacksDecades(moods ytmusic.Moods) bool {
	return len(moods.Decades) == 0
}

// Mood returns the playlists behind a tile.
func (catalogue *Catalogue) Mood(ctx context.Context, id, country, language string) (ytmusic.MoodPage, error) {
	return catalogue.moodPages.Get(ctx, join(id, country, language), func(ctx context.Context) (ytmusic.MoodPage, error) {
		return catalogue.source.Mood(ctx, id, country, language)
	})
}

// Podcast returns a show with its episodes.
func (catalogue *Catalogue) Podcast(ctx context.Context, id, country string) (music.PodcastPage, error) {
	return catalogue.podcasts.Get(ctx, join(id, country), func(ctx context.Context) (music.PodcastPage, error) {
		return catalogue.source.Podcast(ctx, id, country)
	})
}

// PopularPodcasts returns shows for someone who hasn't searched yet.
func (catalogue *Catalogue) PopularPodcasts(ctx context.Context, country string) ([]music.Podcast, error) {
	return catalogue.popular.Get(ctx, country, func(ctx context.Context) ([]music.Podcast, error) {
		return catalogue.source.PopularPodcasts(ctx, country)
	})
}

// findSong returns the video id of the song a query describes. The id a player already
// has saves a search.
func (catalogue *Catalogue) findSong(ctx context.Context, id string, query song.Query, country string) (string, error) {
	if videoID, isVideo := song.VideoFromID(id); isVideo {
		return videoID, nil
	}
	if err := query.Validate(); err != nil {
		return "", fmt.Errorf("%w: %w", ErrQuestion, err)
	}
	found, err := catalogue.Search(ctx, query.SearchText(), ytmusic.Songs, country)
	if err != nil {
		return "", err
	}
	for _, candidate := range found.Songs {
		if query.Fits(candidate.Title, candidate.Artists, candidate.DurationMs) {
			videoID, _ := song.VideoFromID(candidate.ID)
			return videoID, nil
		}
	}
	return "", ytmusic.ErrNotFound
}

// tidy makes the same words typed differently one question.
// show remembers a list of songs and gives its videos better pictures. Known are songs that
// came with them.
func (catalogue *Catalogue) show(ctx context.Context, songs, known []music.Song, country string) []music.Song {
	catalogue.listed.Remember(songs)
	return catalogue.covers.Improve(ctx, songs, known, country)
}

func tidy(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

func join(parts ...string) string {
	return strings.Join(parts, "\n")
}
