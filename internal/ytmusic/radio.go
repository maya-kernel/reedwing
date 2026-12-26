package ytmusic

import (
	"context"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	songRadioPrefix = "RDAMVM"
	listRadioPrefix = "RDAMPL"
)

// Song returns what the song in a video is called.
func (client *Client) Song(ctx context.Context, videoID string) (music.Song, error) {
	answer, err := client.askForQueue(ctx, videoID, "")
	if err != nil {
		return music.Song{}, err
	}
	songs := queueIn(answer)
	if len(songs) == 0 || songs[0].ID != song.IDFromVideo(videoID) {
		return music.Song{}, ErrNotFound
	}
	return songs[0], nil
}

// SongRadio returns songs like the one in a video, without that song.
func (client *Client) SongRadio(ctx context.Context, videoID, country string) ([]music.Song, error) {
	answer, err := client.askForQueue(ctx, videoID, country)
	if err != nil {
		return nil, err
	}
	songs := queueIn(answer)
	if len(songs) > 0 && songs[0].ID == song.IDFromVideo(videoID) {
		songs = songs[1:]
	}
	return songs, nil
}

// PlaylistRadio returns songs like those in a playlist or an album's playlist.
func (client *Client) PlaylistRadio(ctx context.Context, playlistID, country string) ([]music.Song, error) {
	return client.queueOf(ctx, listRadioPrefix+playlistID, country)
}

// ArtistRadio returns songs by an artist and others like them.
func (client *Client) ArtistRadio(ctx context.Context, id, country string) ([]music.Song, error) {
	page, err := client.browse(ctx, place{country: country}, id, "")
	if err != nil {
		return nil, err
	}
	radio := page.at("header").first("startRadioButton").first("playlistId").string()
	if radio == "" {
		return nil, ErrNotFound
	}
	return client.queueOf(ctx, radio, country)
}

// AlbumRadio returns songs like those on a release.
func (client *Client) AlbumRadio(ctx context.Context, id, country string) ([]music.Song, error) {
	answer, err := client.browse(ctx, place{country: country}, id, "")
	if err != nil {
		return nil, err
	}
	playlistID := readHeader(answer).playlistID
	if !IsPlaylistID(playlistID) {
		return nil, ErrNotFound
	}
	return client.PlaylistRadio(ctx, playlistID, country)
}

func (client *Client) askForQueue(ctx context.Context, videoID, country string) (node, error) {
	return client.ask(ctx, "next", place{country: country}, map[string]any{
		"videoId":     videoID,
		"playlistId":  songRadioPrefix + videoID,
		"isAudioOnly": true,
	})
}

func (client *Client) queueOf(ctx context.Context, playlistID, country string) ([]music.Song, error) {
	answer, err := client.ask(ctx, "next", place{country: country}, map[string]any{
		"playlistId":  playlistID,
		"isAudioOnly": true,
	})
	if err != nil {
		return nil, err
	}
	return queueIn(answer), nil
}

func queueIn(answer node) []music.Song {
	entries := answer.first("playlistPanelRenderer").at("contents").items()
	return songsFrom(itemsFrom(entries), details{}, "")
}
