package catalogue

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

// ErrLink means a link doesn't lead to a playlist or an album.
var ErrLink = errors.New("this isn't a link to a YouTube playlist or album")

var youtubeHosts = map[string]bool{
	"youtube.com": true, "www.youtube.com": true, "m.youtube.com": true, "music.youtube.com": true, "youtu.be": true,
}

// Import returns every song behind a link to a playlist or an album.
func (catalogue *Catalogue) Import(ctx context.Context, link string) (music.PlaylistPage, error) {
	playlistID, albumID, err := readLink(link)
	if err != nil {
		return music.PlaylistPage{}, err
	}
	if albumID != "" {
		album, err := catalogue.Album(ctx, albumID, "")
		return asPlaylist(album), err
	}
	page, err := catalogue.imports.Get(ctx, playlistID, func(ctx context.Context) (music.PlaylistPage, error) {
		return catalogue.source.Playlist(ctx, playlistID, "", maxImportSongs)
	})
	page.Songs = catalogue.covers.Improve(ctx, page.Songs, page.Songs, "")
	return page, err
}

// readLink understands addresses with ?list=, and YouTube Music's own album addresses.
func readLink(link string) (playlistID, albumID string, err error) {
	parsed, err := url.Parse(strings.TrimSpace(link))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || !youtubeHosts[parsed.Host] {
		return "", "", ErrLink
	}
	if id := parsed.Query().Get("list"); ytmusic.IsPlaylistID(id) {
		return id, "", nil
	}
	if id, isPage := strings.CutPrefix(parsed.Path, "/browse/"); isPage {
		if ytmusic.IsAlbumID(id) {
			return "", id, nil
		}
		if id = strings.TrimPrefix(id, "VL"); ytmusic.IsPlaylistID(id) {
			return id, "", nil
		}
	}
	return "", "", ErrLink
}

func asPlaylist(album music.AlbumPage) music.PlaylistPage {
	return music.PlaylistPage{
		Playlist: music.Playlist{
			ID:         album.ID,
			Title:      album.Title,
			Owner:      strings.Join(album.Artists, ", "),
			SongCount:  len(album.Songs),
			ArtworkURL: album.ArtworkURL,
		},
		Description: album.Description,
		Songs:       album.Songs,
	}
}
