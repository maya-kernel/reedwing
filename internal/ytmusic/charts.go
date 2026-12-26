package ytmusic

import (
	"context"
	"slices"
	"strings"

	"github.com/maya-kernel/reedwing/internal/music"
)

const (
	chartsPage      = "FEmusic_charts"
	newReleasesPage = "FEmusic_new_releases"

	// Worldwide is what the charts call every country together.
	Worldwide = "ZZ"
)

// Charts is what is popular in a country, or worldwide.
type Charts struct {
	// Country is empty when these are the worldwide charts.
	Country string
	// Countries have charts of their own.
	Countries []string
	// SongLists lead to playlists, the most current one first.
	SongLists []music.Playlist
	Artists   []music.Artist
}

// Charts reads what is popular. A country without charts gets the worldwide ones.
func (client *Client) Charts(ctx context.Context, country string) (Charts, error) {
	wanted := orDefault(country, Worldwide)
	answer, err := client.ask(ctx, "browse", place{country: country}, map[string]any{
		"browseId": chartsPage,
		"formData": map[string]any{"selectedValues": []string{wanted}},
	})
	if err != nil {
		return Charts{}, err
	}

	charts := Charts{Countries: []string{}, Artists: []music.Artist{}}
	for _, token := range answer.at("frameworkUpdates").all("opaqueToken") {
		if code := token.string(); len(code) == len(Worldwide) && code != Worldwide {
			charts.Countries = append(charts.Countries, code)
		}
	}
	slices.Sort(charts.Countries)
	charts.Countries = slices.Compact(charts.Countries)
	if slices.Contains(charts.Countries, wanted) {
		charts.Country = wanted
	}

	for _, section := range sectionsOf(answer) {
		items := itemsFrom(section.at("musicCarouselShelfRenderer", "contents").items())
		if artists := listOf(items, item.asArtist); len(artists) > len(charts.Artists) {
			charts.Artists = artists
		}
		if lists := listOf(items, item.asPlaylist); len(charts.SongLists) == 0 {
			charts.SongLists = lists
		}
	}
	// "Trending" changes every day and holds songs, not only videos.
	slices.SortStableFunc(charts.SongLists, func(first, second music.Playlist) int {
		return trendingRank(first) - trendingRank(second)
	})
	return charts, nil
}

func trendingRank(list music.Playlist) int {
	if strings.HasPrefix(list.Title, "Trending") {
		return 0
	}
	return 1
}

// NewReleases reads the albums and singles that just came out.
func (client *Client) NewReleases(ctx context.Context, country string) ([]music.Album, error) {
	answer, err := client.browse(ctx, place{country: country}, newReleasesPage, "")
	if err != nil {
		return nil, err
	}
	for _, section := range sectionsOf(answer) {
		items := itemsFrom(section.at("musicCarouselShelfRenderer", "contents").items())
		if albums := listOf(items, item.asAlbum); len(albums) > 0 {
			return albums, nil
		}
	}
	return nil, ErrNotFound
}
