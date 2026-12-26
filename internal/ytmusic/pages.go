package ytmusic

import (
	"context"
	"sync"

	"github.com/maya-kernel/reedwing/internal/music"
)

// Enough for a page. More only makes it slow.
const maxArtistSongs = 50

// Artist reads an artist's page, with all releases where the page itself shows only some.
func (client *Client) Artist(ctx context.Context, id, country string) (music.ArtistPage, error) {
	from := place{country: country}
	answer, err := client.browse(ctx, from, id, "")
	if err != nil {
		return music.ArtistPage{}, err
	}
	header := answer.at("header", "musicImmersiveHeaderRenderer")
	if !header.exists() {
		header = answer.at("header", "musicVisualHeaderRenderer")
	}
	name := header.at("title").text()
	if name == "" {
		return music.ArtistPage{}, ErrNotFound
	}

	artist := details{artists: []string{name}, artistID: id}
	page := music.ArtistPage{
		Artist:         music.Artist{ID: id, Name: name, ArtworkURL: pictureFrom(header.at("thumbnail"))},
		Description:    header.at("description").text(),
		Songs:          []music.Song{},
		Albums:         []music.Album{},
		Singles:        []music.Album{},
		Videos:         []music.Song{},
		Playlists:      []music.Playlist{},
		SimilarArtists: []music.Artist{},
	}

	var more sync.WaitGroup
	for _, section := range sectionsOf(answer) {
		client.readArtistSection(ctx, from, section, artist, &page, &more)
	}
	more.Wait()
	return page, nil
}

// readArtistSection fills in one part of the page. Each part goes to a field of its
// own, so the lists that need another question can arrive at the same time.
func (client *Client) readArtistSection(ctx context.Context, from place, section node, artist details, page *music.ArtistPage, more *sync.WaitGroup) {
	if shelf := section.at("musicShelfRenderer"); shelf.exists() {
		page.Songs = songsFrom(itemsFrom(shelf.at("contents").items()), artist, page.ArtworkURL)
		more.Go(func() { client.readAllSongs(ctx, from, shelf, artist, page) })
		return
	}

	shelf := section.at("musicCarouselShelfRenderer")
	items := itemsFrom(shelf.at("contents").items())
	switch titleOf(shelf) {
	case "Albums":
		page.Albums = releasesOf(items, artist, music.FullAlbum)
		more.Go(func() { client.readAllReleases(ctx, from, shelf, artist, music.FullAlbum, &page.Albums) })
	case "Singles & EPs", "Singles":
		page.Singles = releasesOf(items, artist, music.Single)
		more.Go(func() { client.readAllReleases(ctx, from, shelf, artist, music.Single, &page.Singles) })
	case "Videos":
		page.Videos = songsFrom(items, artist, "")
	case "Featured on":
		page.Playlists = listOf(items, item.asPlaylist)
	case "Fans might also like":
		page.SimilarArtists = listOf(items, item.asArtist)
	}
}

func (client *Client) readAllSongs(ctx context.Context, from place, shelf node, artist details, page *music.ArtistPage) {
	id, hasMore := playlistFromBrowse(shelf.at("bottomEndpoint", "browseEndpoint", "browseId").string())
	if !hasMore {
		return
	}
	// Without this the page still has the first few songs.
	if songs, err := client.Playlist(ctx, id, from.country, maxArtistSongs); err == nil && len(songs.Songs) > len(page.Songs) {
		page.Songs = songs.Songs[:min(len(songs.Songs), maxArtistSongs)]
	}
}

func (client *Client) readAllReleases(ctx context.Context, from place, shelf node, artist details, usual music.ReleaseKind, releases *[]music.Album) {
	button := shelf.at("header").first("moreContentButton").first("browseEndpoint")
	if !button.exists() {
		return
	}
	answer, err := client.browse(ctx, from, button.at("browseId").string(), button.at("params").string())
	if err != nil {
		return
	}
	all := releasesOf(itemsFrom(answer.first("gridRenderer").at("items").items()), artist, usual)
	if len(all) > len(*releases) {
		*releases = all
	}
}

// releasesOf reads an artist's releases, which don't repeat whose they are.
func releasesOf(items []item, artist details, usual music.ReleaseKind) []music.Album {
	return listOf(items, func(read item) (music.Album, bool) {
		album, isAlbum := read.asAlbum()
		album.Artists, album.ArtistID = artist.artists, artist.artistID
		if album.Kind == "" {
			album.Kind = usual
		}
		return album, isAlbum
	})
}

// Album reads a release with its songs.
func (client *Client) Album(ctx context.Context, id, country string) (music.AlbumPage, error) {
	from := place{country: country}
	answer, err := client.browse(ctx, from, id, "")
	if err != nil {
		return music.AlbumPage{}, err
	}
	header := readHeader(answer)
	if header.title == "" {
		return music.AlbumPage{}, ErrNotFound
	}

	header.browseID = id
	album, _ := header.asAlbum()
	songDetails := header.details
	songDetails.album, songDetails.albumID = header.title, id
	page := music.AlbumPage{
		Album:       album,
		Description: header.description,
		Songs:       songsFrom(itemsFrom(answer.first("musicShelfRenderer").at("contents").items()), songDetails, header.picture),
	}
	page.Songs = client.withoutVideos(ctx, page.Songs, header, songDetails)
	return page, nil
}

// withoutVideos swaps the music videos an album's page plays for the songs themselves,
// which only the album's own playlist names.
func (client *Client) withoutVideos(ctx context.Context, songs []music.Song, header header, album details) []music.Song {
	hasVideo := false
	for _, song := range songs {
		hasVideo = hasVideo || song.IsVideo
	}
	if !hasVideo || !IsPlaylistID(header.playlistID) {
		return songs
	}

	answer, err := client.browse(ctx, place{}, playlistBrowsePrefix+header.playlistID, "")
	if err != nil {
		return songs
	}
	proper := songsFrom(itemsFrom(playlistRows(answer)), album, header.picture)
	if len(proper) != len(songs) {
		return songs
	}
	for position := range proper {
		// The album's page knows best who is on it.
		proper[position].Album, proper[position].AlbumID = album.album, album.albumID
		proper[position].ArtworkURL = songs[position].ArtworkURL
	}
	return proper
}

// Playlist reads a playlist with at least the first wanted songs, if it has as many.
func (client *Client) Playlist(ctx context.Context, id, country string, wanted int) (music.PlaylistPage, error) {
	from := place{country: country}
	answer, err := client.browse(ctx, from, playlistBrowsePrefix+id, "")
	if err != nil {
		return music.PlaylistPage{}, err
	}
	header := readHeader(answer)
	rows := playlistRows(answer)
	if header.title == "" && len(rows) == 0 {
		return music.PlaylistPage{}, ErrNotFound
	}

	for next := nextRowsToken(rows); next != "" && len(rows) < wanted; next = nextRowsToken(rows) {
		answer, err := client.ask(ctx, "browse", from, map[string]any{"continuation": next})
		if err != nil {
			return music.PlaylistPage{}, err
		}
		more := answer.at("onResponseReceivedActions", 0, "appendContinuationItemsAction", "continuationItems").items()
		if len(more) == 0 {
			break
		}
		// The last row only leads to the next ones.
		rows = append(rows[:len(rows)-1], more...)
	}

	header.browseID = playlistBrowsePrefix + id
	playlist, _ := header.asPlaylist()
	return music.PlaylistPage{
		Playlist:    playlist,
		Description: header.description,
		Songs:       playlistEntriesFrom(itemsFrom(rows), header.picture),
		IsPartial:   nextRowsToken(rows) != "",
	}, nil
}

func playlistRows(answer node) []node {
	return answer.first("musicPlaylistShelfRenderer").at("contents").items()
}

func nextRowsToken(rows []node) string {
	if len(rows) == 0 {
		return ""
	}
	return rows[len(rows)-1].at("continuationItemRenderer", "continuationEndpoint", "continuationCommand", "token").string()
}

// header is the top of an album's, a playlist's or a show's page.
type header struct {
	item
	description string
	playlistID  string
}

func readHeader(answer node) header {
	part := answer.first("musicResponsiveHeaderRenderer")
	read := header{
		item: item{
			title:      part.at("title").text(),
			picture:    pictureFrom(part.at("thumbnail")),
			isExplicit: isExplicit(part.at("subtitleBadge")),
		},
		description: part.at("description").first("description").text(),
		playlistID:  part.at("buttons").first("playlistId").string(),
	}
	read.read(part.at("straplineTextOne"))
	owner := part.at("facepile", "avatarStackViewModel", "text", "content").string()
	if len(read.artists) == 0 && owner != "" && !serviceNames[owner] {
		read.artists = []string{owner}
	}
	read.read(part.at("subtitle"))
	read.read(part.at("secondSubtitle"))
	return read
}

// titleOf returns what a list of its own on a page is called.
func titleOf(shelf node) string {
	return shelf.at("header", "musicCarouselShelfBasicHeaderRenderer", "title").text()
}

func sectionsOf(answer node) []node {
	return answer.at("contents", "singleColumnBrowseResultsRenderer", "tabs", 0, "tabRenderer", "content",
		"sectionListRenderer", "contents").items()
}
