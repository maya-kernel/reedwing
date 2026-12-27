// Package music holds what Reedwing can tell a player about music. The JSON is part of
// the contract in docs/API.md.
package music

import "slices"

// Song is a song, or a video of one.
type Song struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Artists    []string `json:"artists"`
	ArtistID   string   `json:"artistId,omitempty"`
	Album      string   `json:"album,omitempty"`
	AlbumID    string   `json:"albumId,omitempty"`
	DurationMs int64    `json:"durationMs,omitempty"`
	ArtworkURL string   `json:"artworkUrl,omitempty"`
	IsExplicit bool     `json:"isExplicit,omitempty"`
	IsVideo    bool     `json:"isVideo,omitempty"`
}

// ReleaseKind says how large a release is.
type ReleaseKind string

const (
	FullAlbum ReleaseKind = "album"
	Single    ReleaseKind = "single"
	EP        ReleaseKind = "ep"
)

// Album is a release, without its songs.
type Album struct {
	ID         string      `json:"id"`
	Title      string      `json:"title"`
	Artists    []string    `json:"artists,omitempty"`
	ArtistID   string      `json:"artistId,omitempty"`
	Kind       ReleaseKind `json:"kind,omitempty"`
	Year       int         `json:"year,omitempty"`
	ArtworkURL string      `json:"artworkUrl,omitempty"`
	IsExplicit bool        `json:"isExplicit,omitempty"`
}

// Artist is a name and a face.
type Artist struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ArtworkURL string `json:"artworkUrl,omitempty"`
}

// Playlist is a list somebody made, without its songs.
type Playlist struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Owner      string `json:"owner,omitempty"`
	SongCount  int    `json:"songCount,omitempty"`
	ArtworkURL string `json:"artworkUrl,omitempty"`
}

// Podcast is a show, without its episodes.
type Podcast struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Author     string `json:"author,omitempty"`
	ArtworkURL string `json:"artworkUrl,omitempty"`
}

// Episode is one part of a podcast. It plays like a song.
type Episode struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Podcast     string `json:"podcast,omitempty"`
	PodcastID   string `json:"podcastId,omitempty"`
	Description string `json:"description,omitempty"`
	// PublishedOn is a day such as 2026-06-13.
	PublishedOn string `json:"publishedOn,omitempty"`
	DurationMs  int64  `json:"durationMs,omitempty"`
	ArtworkURL  string `json:"artworkUrl,omitempty"`
}

// Station is a live radio station.
type Station struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Country    string   `json:"country,omitempty"`
	Languages  []string `json:"languages,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	ArtworkURL string   `json:"artworkUrl,omitempty"`
}

// ArtistPage is everything about one artist.
type ArtistPage struct {
	Artist
	Description    string     `json:"description,omitempty"`
	Songs          []Song     `json:"songs"`
	Albums         []Album    `json:"albums"`
	Singles        []Album    `json:"singles"`
	Videos         []Song     `json:"videos"`
	Playlists      []Playlist `json:"playlists"`
	SimilarArtists []Artist   `json:"similarArtists"`
}

// AlbumPage is a release with its songs, in order.
type AlbumPage struct {
	Album
	Description string `json:"description,omitempty"`
	Songs       []Song `json:"songs"`
}

// PlaylistPage is a playlist with its songs, in order.
type PlaylistPage struct {
	Playlist
	Description string `json:"description,omitempty"`
	Songs       []Song `json:"songs"`
	// IsPartial means the playlist goes on after the last song here.
	IsPartial bool `json:"isPartial,omitempty"`
}

// PodcastPage is a show with its episodes, the newest first.
type PodcastPage struct {
	Podcast
	Description string    `json:"description,omitempty"`
	Episodes    []Episode `json:"episodes"`
}

// WithoutExplicit leaves out songs marked as explicit.
func WithoutExplicit(songs []Song) []Song {
	return without(songs, func(song Song) bool { return song.IsExplicit })
}

// AlbumsWithoutExplicit leaves out releases marked as explicit.
func AlbumsWithoutExplicit(albums []Album) []Album {
	return without(albums, func(album Album) bool { return album.IsExplicit })
}

// without never changes the list it is given: kept answers are shared.
func without[T any](items []T, isUnwanted func(T) bool) []T {
	if !slices.ContainsFunc(items, isUnwanted) {
		return items
	}
	left := make([]T, 0, len(items))
	for _, item := range items {
		if !isUnwanted(item) {
			left = append(left, item)
		}
	}
	return left
}
