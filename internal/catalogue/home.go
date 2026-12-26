package catalogue

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

const (
	maxHomeEntries = 50
	// Languages have a row each, made from YouTube Music's own playlists.
	maxLanguageLists = 20
)

// HomeWishes says what Home should hold.
type HomeWishes struct {
	Country   string
	Languages []string
	// IsWanted leaves out rows someone switched off.
	IsWanted func(music.Category) bool
}

type rowMaker func(ctx context.Context) ([]music.Row, error)

// Home returns the rows that could be made. One that fails is left out; the error is
// only for when there are none at all.
func (catalogue *Catalogue) Home(ctx context.Context, wishes HomeWishes) ([]music.Row, error) {
	makers := []rowMaker{func(ctx context.Context) ([]music.Row, error) {
		return catalogue.chartRows(ctx, wishes)
	}}
	if wishes.IsWanted(music.NewReleases) {
		makers = append(makers, func(ctx context.Context) ([]music.Row, error) {
			return catalogue.newReleaseRow(ctx, wishes.Country)
		})
	}
	for _, language := range wishes.Languages {
		makers = append(makers, func(ctx context.Context) ([]music.Row, error) {
			return catalogue.languageRow(ctx, language)
		})
	}

	made, failures := make([][]music.Row, len(makers)), make([]error, len(makers))
	var making sync.WaitGroup
	for position, makeRows := range makers {
		making.Go(func() { made[position], failures[position] = makeRows(ctx) })
	}
	making.Wait()

	rows := []music.Row{}
	for position := range makers {
		rows = append(rows, made[position]...)
		if failures[position] != nil {
			slog.Warn("could not make a part of Home", "error", failures[position])
		}
	}
	if len(rows) == 0 {
		return rows, errors.Join(failures...)
	}
	return rows, nil
}

func (catalogue *Catalogue) chartRows(ctx context.Context, wishes HomeWishes) ([]music.Row, error) {
	charts, err := catalogue.charts.Get(ctx, wishes.Country, func(ctx context.Context) (ytmusic.Charts, error) {
		return catalogue.source.Charts(ctx, wishes.Country)
	})
	if err != nil {
		return nil, err
	}

	var rows []music.Row
	if wishes.IsWanted(music.TopSongs) && len(charts.SongLists) > 0 {
		top, err := catalogue.Playlist(ctx, charts.SongLists[0].ID, wishes.Country)
		if err != nil {
			slog.Warn("could not read the top songs", "error", err)
		} else if len(top.Songs) > 0 {
			rows = append(rows, music.Row{
				Category: music.TopSongs, Title: "Top songs", Country: charts.Country,
				Songs: firstOf(top.Songs, maxHomeEntries),
			})
		}
	}
	if wishes.IsWanted(music.PopularArtists) && len(charts.Artists) > 0 {
		rows = append(rows, music.Row{
			Category: music.PopularArtists, Title: "Popular artists", Country: charts.Country,
			Artists: firstOf(charts.Artists, maxHomeEntries),
		})
	}
	if wishes.IsWanted(music.Countries) && len(charts.Countries) > 0 {
		rows = append(rows, music.Row{Category: music.Countries, Title: "Around the world", Countries: charts.Countries})
	}
	return withIDs(rows), nil
}

func (catalogue *Catalogue) newReleaseRow(ctx context.Context, country string) ([]music.Row, error) {
	albums, err := catalogue.releases.Get(ctx, country, func(ctx context.Context) ([]music.Album, error) {
		return catalogue.source.NewReleases(ctx, country)
	})
	if err != nil {
		return nil, err
	}
	return withIDs([]music.Row{{
		Category: music.NewReleases, Title: "New releases", Country: country,
		Albums: firstOf(albums, maxHomeEntries),
	}}), nil
}

func (catalogue *Catalogue) languageRow(ctx context.Context, code string) ([]music.Row, error) {
	name := music.LanguageName(code)
	if name == "" {
		return nil, nil
	}
	found, err := catalogue.Search(ctx, name+" hits", ytmusic.Playlists, "")
	if err != nil || len(found.Playlists) == 0 {
		return nil, err
	}
	return []music.Row{{
		ID: string(music.LanguageMusic) + "-" + code, Category: music.LanguageMusic, Title: name + " music", Language: code,
		Playlists: firstOf(found.Playlists, maxLanguageLists),
	}}, nil
}

// withIDs names rows after their category: there is one of each.
func withIDs(rows []music.Row) []music.Row {
	for position := range rows {
		rows[position].ID = string(rows[position].Category)
	}
	return rows
}

func firstOf[Value any](list []Value, count int) []Value {
	return list[:min(len(list), count)]
}
