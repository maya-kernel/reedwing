package catalogue

import (
	"context"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/song"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

// Seed is what radio starts from: one of the ids, or a song's details.
type Seed struct {
	SongID     string `json:"songId"`
	ArtistID   string `json:"artistId"`
	AlbumID    string `json:"albumId"`
	PlaylistID string `json:"playlistId"`
	song.Query
}

// Radio returns songs that go with the seed.
func (catalogue *Catalogue) Radio(ctx context.Context, seed Seed, country string) ([]music.Song, error) {
	switch {
	case ytmusic.IsArtistID(seed.ArtistID):
		return catalogue.radio(ctx, seed.ArtistID, country, catalogue.source.ArtistRadio)
	case ytmusic.IsAlbumID(seed.AlbumID):
		return catalogue.radio(ctx, seed.AlbumID, country, catalogue.source.AlbumRadio)
	case ytmusic.IsPlaylistID(seed.PlaylistID):
		return catalogue.radio(ctx, seed.PlaylistID, country, catalogue.source.PlaylistRadio)
	}

	videoID, err := catalogue.findSong(ctx, seed.SongID, seed.Query, country)
	if err != nil {
		return nil, err
	}
	return catalogue.radio(ctx, videoID, country, catalogue.source.SongRadio)
}

func (catalogue *Catalogue) radio(
	ctx context.Context,
	id, country string,
	ask func(ctx context.Context, id, country string) ([]music.Song, error),
) ([]music.Song, error) {
	songs, err := catalogue.radios.Get(ctx, join(id, country), func(ctx context.Context) ([]music.Song, error) {
		return ask(ctx, id, country)
	})
	return catalogue.covers.Improve(ctx, songs, songs, country), err
}
