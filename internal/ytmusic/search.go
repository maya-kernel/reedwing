package ytmusic

import (
	"context"
	"slices"
	"sync"

	"github.com/maya-kernel/reedwing/internal/music"
)

// Kind is what a search looks for.
type Kind string

const (
	// Everything gives some of each kind.
	Everything Kind = ""
	Songs      Kind = "songs"
	Videos     Kind = "videos"
	Albums     Kind = "albums"
	Artists    Kind = "artists"
	Playlists  Kind = "playlists"
	Podcasts   Kind = "podcasts"
)

// kindFilters are what the website sends when a filter is chosen.
var kindFilters = map[Kind]string{
	Songs:     "EgWKAQIIAWoKEAkQBRAKEAMQBA==",
	Videos:    "EgWKAQIQAWoKEAkQBRAKEAMQBA==",
	Albums:    "EgWKAQIYAWoKEAkQBRAKEAMQBA==",
	Artists:   "EgWKAQIgAWoKEAkQBRAKEAMQBA==",
	Playlists: "EgeKAQQoADgBagwQDhAKEAMQBBAJEAU=",
	Podcasts:  "EgWKAQJQAWoKEAkQBRAKEAMQBA==",
}

// Found is what a search gives. The lists hold the best first.
type Found struct {
	// Top is the best match of all: the first entry of the list it names. It is
	// empty when nothing stands out.
	Top       Kind             `json:"top,omitempty"`
	Songs     []music.Song     `json:"songs"`
	Videos    []music.Song     `json:"videos"`
	Albums    []music.Album    `json:"albums"`
	Artists   []music.Artist   `json:"artists"`
	Playlists []music.Playlist `json:"playlists"`
	Podcasts  []music.Podcast  `json:"podcasts"`
}

// IsKind says whether a search can look for this.
func IsKind(kind Kind) bool {
	return kind == Everything || kindFilters[kind] != ""
}

// Search looks for text, as people in a country would find it.
func (client *Client) Search(ctx context.Context, text string, kind Kind, country string) (Found, error) {
	from := place{country: country}
	if kind != Everything {
		answer, err := client.searchFor(ctx, text, kind, from)
		if err != nil {
			return Found{}, err
		}
		return foundIn(itemsFrom(rowsOf(answer))), nil
	}

	// The mixed answer has few songs and leaves out their length and album.
	var mixed, songs node
	var mixedErr, songsErr error
	var questions sync.WaitGroup
	questions.Go(func() { mixed, mixedErr = client.searchFor(ctx, text, Everything, from) })
	questions.Go(func() { songs, songsErr = client.searchFor(ctx, text, Songs, from) })
	questions.Wait()
	if mixedErr != nil {
		return Found{}, mixedErr
	}
	if songsErr != nil {
		return Found{}, songsErr
	}
	return mix(mixed, foundIn(itemsFrom(rowsOf(songs))).Songs), nil
}

// Suggest completes what someone has typed so far.
func (client *Client) Suggest(ctx context.Context, text, country string) ([]string, error) {
	answer, err := client.ask(ctx, "music/get_search_suggestions", place{country: country}, map[string]any{"input": text})
	if err != nil {
		return nil, err
	}
	suggestions := []string{}
	for _, suggestion := range answer.all("searchSuggestionRenderer") {
		if words := suggestion.at("navigationEndpoint", "searchEndpoint", "query").string(); words != "" {
			suggestions = append(suggestions, words)
		}
	}
	return suggestions, nil
}

func (client *Client) searchFor(ctx context.Context, text string, kind Kind, from place) (node, error) {
	question := map[string]any{"query": text}
	if filter := kindFilters[kind]; filter != "" {
		question["params"] = filter
	}
	return client.ask(ctx, "search", from, question)
}

func resultsOf(answer node) node {
	return answer.at("contents", "tabbedSearchResultsRenderer", "tabs", 0, "tabRenderer", "content",
		"sectionListRenderer", "contents")
}

func rowsOf(answer node) []node {
	var rows []node
	for _, section := range resultsOf(answer).items() {
		rows = append(rows, section.at("musicShelfRenderer", "contents").items()...)
		rows = append(rows, section.at("itemSectionRenderer", "contents").items()...)
	}
	return rows
}

func foundIn(items []item) Found {
	songs := songsFrom(items, details{}, "")
	return Found{
		Songs:     slices.DeleteFunc(slices.Clone(songs), func(song music.Song) bool { return song.IsVideo }),
		Videos:    slices.DeleteFunc(songs, func(song music.Song) bool { return !song.IsVideo }),
		Albums:    listOf(items, item.asAlbum),
		Artists:   listOf(items, item.asArtist),
		Playlists: listOf(items, item.asPlaylist),
		Podcasts:  listOf(items, item.asPodcast),
	}
}

// mix puts the best match first in its list, and the full list of songs in place of the
// few in the mixed answer.
func mix(answer node, songs []music.Song) Found {
	found := foundIn(itemsFrom(rowsOf(answer)))
	found.Songs = songs

	card := resultsOf(answer).first("musicCardShelfRenderer")
	best := readTopCard(card)
	if best.kind == "Artist" && len(best.artists) == 0 {
		best.artists, best.artistID = []string{best.title}, best.browseID
	}
	if song, isSong := best.asSong(); isSong && len(song.Artists) > 0 {
		if song.IsVideo {
			found.Top, found.Videos = Videos, putFirst(found.Videos, song, songID)
		} else {
			found.Top, found.Songs = Songs, putFirst(found.Songs, song, songID)
		}
	}
	if album, isAlbum := best.asAlbum(); isAlbum {
		found.Top, found.Albums = Albums, putFirst(found.Albums, album, albumID)
	}
	if artist, isArtist := best.asArtist(); isArtist {
		found.Top, found.Artists = Artists, putFirst(found.Artists, artist, artistID)
	}
	if playlist, isPlaylist := best.asPlaylist(); isPlaylist {
		found.Top, found.Playlists = Playlists, putFirst(found.Playlists, playlist, playlistID)
	}
	return found
}

// readTopCard reads the large card above the results.
func readTopCard(card node) item {
	link := card.at("title", "runs", 0, "navigationEndpoint")
	read := item{
		title:      card.at("title").text(),
		videoID:    link.at("watchEndpoint", "videoId").string(),
		videoType:  videoTypeFrom(link.at("watchEndpoint")),
		browseID:   link.at("browseEndpoint", "browseId").string(),
		picture:    pictureFrom(card.at("thumbnail")),
		isExplicit: isExplicit(card.at("subtitleBadges")),
	}
	read.read(card.at("subtitle"))
	return read
}

func songID(song music.Song) string             { return song.ID }
func albumID(album music.Album) string          { return album.ID }
func artistID(artist music.Artist) string       { return artist.ID }
func playlistID(playlist music.Playlist) string { return playlist.ID }

// putFirst moves an entry to the front, or adds it there. The one in the list knows more.
func putFirst[Value any](list []Value, best Value, idOf func(Value) string) []Value {
	isBest := func(value Value) bool { return idOf(value) == idOf(best) }
	if position := slices.IndexFunc(list, isBest); position >= 0 {
		best = list[position]
		list = slices.Delete(list, position, position+1)
	}
	return slices.Insert(list, 0, best)
}
