package catalogue

import (
	"context"

	"github.com/maya-kernel/reedwing/internal/song"
)

// Lyrics are a song's words. YouTube Music only gives them without times.
type Lyrics struct {
	Text string `json:"text"`
	// Source is who supplied them, to be shown below.
	Source string `json:"source,omitempty"`
}

// LyricsQuery names a song by its id, its details or both.
type LyricsQuery struct {
	SongID string `json:"songId"`
	song.Query
}

// Lyrics returns the words of a song.
func (catalogue *Catalogue) Lyrics(ctx context.Context, query LyricsQuery) (Lyrics, error) {
	videoID, err := catalogue.findSong(ctx, query.SongID, query.Query, "")
	if err != nil {
		return Lyrics{}, err
	}
	return catalogue.lyrics.Get(ctx, videoID, func(ctx context.Context) (Lyrics, error) {
		text, source, err := catalogue.source.Lyrics(ctx, videoID)
		return Lyrics{Text: text, Source: source}, err
	})
}
