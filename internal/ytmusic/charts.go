package ytmusic

import (
	"context"
	"regexp"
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
	// GenreLists are charts of one genre or language each, and named after it. Only some
	// countries have them.
	GenreLists []music.Playlist
	Artists    []music.Artist
}

// Releases is what just came out.
type Releases struct {
	// Albums are singles too.
	Albums []music.Album
	// SongListID is of the editors' playlist of new songs. It is empty without one.
	SongListID string
}

// genreInTitle finds the name in titles such as "Top Weekly Videos Tamil" and
// "Top 50 Jazz Music Videos United States".
var genreInTitle = regexp.MustCompile(`^Top (?:Weekly Videos|\d+) (.+?)(?: Music Videos .*)?$`)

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
		lists := listOf(items, item.asPlaylist)
		if len(charts.SongLists) == 0 {
			charts.SongLists = lists
		} else if len(charts.GenreLists) == 0 {
			charts.GenreLists = namedAfterGenres(lists)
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

func namedAfterGenres(lists []music.Playlist) []music.Playlist {
	for position, list := range lists {
		if parts := genreInTitle.FindStringSubmatch(list.Title); parts != nil {
			lists[position].Title = parts[1]
		}
	}
	return lists
}

// NewReleases reads what just came out.
func (client *Client) NewReleases(ctx context.Context, country string) (Releases, error) {
	answer, err := client.browse(ctx, place{country: country}, newReleasesPage, "")
	if err != nil {
		return Releases{}, err
	}

	var releases Releases
	for _, section := range sectionsOf(answer) {
		for _, list := range listOf(itemsFrom(section.at("gridRenderer", "items").items()), item.asPlaylist) {
			if releases.SongListID == "" && IsEditorsPlaylistID(list.ID) {
				releases.SongListID = list.ID
			}
		}
		items := itemsFrom(section.at("musicCarouselShelfRenderer", "contents").items())
		if len(releases.Albums) == 0 {
			releases.Albums = listOf(items, item.asAlbum)
		}
	}
	if len(releases.Albums) == 0 && releases.SongListID == "" {
		return Releases{}, ErrNotFound
	}
	return releases, nil
}
