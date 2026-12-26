package ytmusic

import (
	"context"
	"fmt"
	"strings"

	"github.com/maya-kernel/reedwing/internal/music"
)

const (
	moodsPage = "FEmusic_moods_and_genres"
	moodPage  = "FEmusic_moods_and_genres_category"

	decadesTitle = "Decades"
	// Colours come as whole numbers with the opacity in front.
	colorMask = 0xFFFFFF
)

// Mood is a tile that opens playlists: a mood, a genre or a decade.
type Mood struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Color is like #4b00ff.
	Color string `json:"color,omitempty"`
}

// Moods are the tiles, sorted into what they are about.
type Moods struct {
	Moods   []Mood `json:"moods"`
	Genres  []Mood `json:"genres"`
	Decades []Mood `json:"decades"`
}

// MoodRow is some of the playlists behind a tile.
type MoodRow struct {
	Title     string           `json:"title"`
	Playlists []music.Playlist `json:"playlists"`
}

// MoodPage is what opens behind a tile.
type MoodPage struct {
	Title string    `json:"title"`
	Rows  []MoodRow `json:"rows"`
}

// Moods reads the tiles for a country, named in a language.
func (client *Client) Moods(ctx context.Context, country, language string) (Moods, error) {
	english, err := client.browse(ctx, place{country: country}, moodsPage, "")
	if err != nil {
		return Moods{}, err
	}
	names := map[string]string{}
	if language != "" && language != defaultLanguage {
		// Tiles keep their ids in every language. Without this answer they stay English.
		if translated, err := client.browse(ctx, place{country, language}, moodsPage, ""); err == nil {
			for _, tile := range tilesIn(translated) {
				names[tile.ID] = tile.Title
			}
		}
	}

	moods := Moods{Moods: []Mood{}, Genres: []Mood{}, Decades: []Mood{}}
	for _, grid := range english.all("gridRenderer") {
		isGenres := gridTitle(grid) == "Genres"
		for _, tile := range tilesIn(grid) {
			if tile.Title == decadesTitle {
				moods.Decades = client.decades(ctx, country, tile)
				continue
			}
			tile.Title = orDefault(names[tile.ID], tile.Title)
			if isGenres {
				moods.Genres = append(moods.Genres, tile)
			} else {
				moods.Moods = append(moods.Moods, tile)
			}
		}
	}
	if len(moods.Moods)+len(moods.Genres) == 0 {
		return Moods{}, ErrNotFound
	}
	return moods, nil
}

// decades makes a tile of each row behind the one tile YouTube has for all of them.
func (client *Client) decades(ctx context.Context, country string, tile Mood) []Mood {
	page, err := client.Mood(ctx, tile.ID, country, "")
	if err != nil {
		return []Mood{}
	}
	decades := make([]Mood, 0, len(page.Rows))
	for _, row := range page.Rows {
		if id := tile.ID + "." + row.Title; IsMoodID(id) {
			decades = append(decades, Mood{ID: id, Title: row.Title, Color: tile.Color})
		}
	}
	return decades
}

// Mood reads the playlists behind a tile.
func (client *Client) Mood(ctx context.Context, id, country, language string) (MoodPage, error) {
	parameters, decade, isDecade := strings.Cut(id, ".")
	if isDecade {
		language = ""
	}
	answer, err := client.browse(ctx, place{country, language}, moodPage, parameters)
	if err != nil {
		return MoodPage{}, err
	}

	page := MoodPage{Title: answer.at("header", "musicHeaderRenderer", "title").text(), Rows: []MoodRow{}}
	for _, section := range sectionsOf(answer) {
		shelf := section.at("musicCarouselShelfRenderer")
		title, entries := titleOf(shelf), shelf.at("contents").items()
		if grid := section.at("gridRenderer"); grid.exists() {
			title, entries = gridTitle(grid), grid.at("items").items()
		}
		row := MoodRow{Title: title, Playlists: listOf(itemsFrom(entries), item.asPlaylist)}
		if len(row.Playlists) > 0 && (!isDecade || row.Title == decade) {
			page.Rows = append(page.Rows, row)
		}
	}
	if len(page.Rows) == 0 {
		return MoodPage{}, ErrNotFound
	}
	if isDecade {
		page.Title = decade
	}
	return page, nil
}

func gridTitle(grid node) string {
	return grid.at("header", "gridHeaderRenderer", "title").text()
}

func tilesIn(part node) []Mood {
	var tiles []Mood
	for _, button := range part.all("musicNavigationButtonRenderer") {
		tile := Mood{
			ID:    button.at("clickCommand", "browseEndpoint", "params").string(),
			Title: button.at("buttonText").text(),
		}
		if color, hasColor := button.at("solid", "leftStripeColor").value.(float64); hasColor {
			tile.Color = fmt.Sprintf("#%06x", uint32(color)&colorMask)
		}
		if IsMoodID(tile.ID) && tile.Title != "" {
			tiles = append(tiles, tile)
		}
	}
	return tiles
}
