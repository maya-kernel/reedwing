package catalogue

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

const (
	// Each genre is a page to ask for.
	maxHitGenres    = 8
	maxHitsPerGenre = 4
	// Editors call them "Pop's Biggest Hits" or "Bollywood Hitlist".
	hitWord = "Hit"
)

// worldGenres stand in where a country has no charts of its own genres.
var worldGenres = []string{"Pop", "Hip-hop", "Rock", "Dance & electronic", "R&B & soul", "Latin"}

// hitsRow takes the editors' playlists of hits from the genres a country listens to.
func (catalogue *Catalogue) hitsRow(ctx context.Context, country string) ([]music.Row, error) {
	genres, err := catalogue.hitGenres(ctx, country)
	if err != nil {
		return nil, err
	}

	hits, failures := make([][]music.Playlist, len(genres)), make([]error, len(genres))
	var reading sync.WaitGroup
	for position, genre := range genres {
		reading.Go(func() { hits[position], failures[position] = catalogue.hitsOf(ctx, genre, country) })
	}
	reading.Wait()
	for position, err := range failures {
		if err != nil {
			slog.Warn("could not read the hits of a genre", "genre", genres[position].Title, "error", err)
		}
	}

	playlists := withoutRepeats(inTurns(hits))
	if len(playlists) == 0 {
		return nil, nil
	}
	return withIDs([]music.Row{{
		Category: music.BiggestHits, Title: "Biggest hits",
		Playlists: firstOf(playlists, maxHomePlaylists),
	}}), nil
}

// hitGenres are the genres with a chart in the country, or else those loved everywhere.
func (catalogue *Catalogue) hitGenres(ctx context.Context, country string) ([]ytmusic.Mood, error) {
	tiles, err := catalogue.Moods(ctx, country, "")
	if err != nil {
		return nil, err
	}

	var charted []string
	if charts, err := catalogue.popularIn(ctx, country); err == nil {
		for _, list := range charts.GenreLists {
			charted = append(charted, list.Title)
		}
	}
	genres := tilesNamed(tiles.Genres, charted)
	if len(genres) == 0 {
		genres = tilesNamed(tiles.Genres, worldGenres)
	}
	return firstOf(genres, maxHitGenres), nil
}

func (catalogue *Catalogue) hitsOf(ctx context.Context, genre ytmusic.Mood, country string) ([]music.Playlist, error) {
	page, err := catalogue.Mood(ctx, genre.ID, country, "")
	if err != nil {
		return nil, err
	}
	var hits []music.Playlist
	for _, row := range page.Rows {
		for _, playlist := range row.Playlists {
			if ytmusic.IsEditorsPlaylistID(playlist.ID) && strings.Contains(playlist.Title, hitWord) {
				hits = append(hits, playlist)
			}
		}
	}
	return firstOf(hits, maxHitsPerGenre), nil
}

// tilesNamed keeps the order of the names. Charts write some of them a little differently.
func tilesNamed(tiles []ytmusic.Mood, names []string) []ytmusic.Mood {
	byName := map[string]ytmusic.Mood{}
	for _, tile := range tiles {
		byName[plainName(tile.Title)] = tile
	}
	var named []ytmusic.Mood
	for _, name := range names {
		if tile, isKnown := byName[plainName(name)]; isKnown {
			named = append(named, tile)
		}
	}
	return named
}

func plainName(name string) string {
	return tidy(strings.ReplaceAll(name, "-", " "))
}

// inTurns takes the first of each list, then the second of each, and so on.
func inTurns[Value any](lists [][]Value) []Value {
	var taken []Value
	for turn, isOver := 0, false; !isOver; turn++ {
		isOver = true
		for _, list := range lists {
			if turn < len(list) {
				taken, isOver = append(taken, list[turn]), false
			}
		}
	}
	return taken
}

// withoutRepeats leaves out playlists under a name that was there already: editors have
// some twice.
func withoutRepeats(playlists []music.Playlist) []music.Playlist {
	seen := map[string]bool{}
	var kept []music.Playlist
	for _, playlist := range playlists {
		if name := tidy(playlist.Title); !seen[name] {
			seen[name] = true
			kept = append(kept, playlist)
		}
	}
	return kept
}
