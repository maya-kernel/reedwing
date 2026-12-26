package ytdlp

import (
	"context"
	"encoding/json"
	"io"

	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	// Previews are the first half minute of songs that cost money.
	trackFormats = "bestaudio[ext=m4a][format_id!*=preview]"
	trackAddress = "https://api.soundcloud.com/tracks/soundcloud%3Atracks%3A"
)

// SoundCloud finds and fetches songs there.
type SoundCloud struct {
	program *Program
}

// SoundCloud uses the same yt-dlp.
func (program *Program) SoundCloud() SoundCloud {
	return SoundCloud{program: program}
}

type trackEntry struct {
	ID       json.Number `json:"id"`
	Title    string      `json:"title"`
	Uploader string      `json:"uploader"`
	Duration float64     `json:"duration"`
}

// Search returns the songs found, best first.
func (cloud SoundCloud) Search(ctx context.Context, text string) ([]song.Candidate, error) {
	var candidates []song.Candidate
	err := search(ctx, cloud.program, "scsearch", text, func(entry trackEntry) {
		id := song.IDFromTrack(entry.ID.String())
		if _, isTrack := song.AddressFromID(id); !isTrack {
			return
		}
		candidates = append(candidates, song.Candidate{
			ID:         id,
			Title:      entry.Title,
			Artist:     entry.Uploader,
			DurationMs: int64(entry.Duration * 1000),
			Source:     "soundcloud",
		})
	})
	return candidates, err
}

// OpenAudio fetches a song. SoundCloud sends it in fragments.
func (cloud SoundCloud) OpenAudio(ctx context.Context, trackID string) (io.ReadCloser, int64, error) {
	return cloud.program.current.Load().openWhole(ctx, trackAddress+trackID, trackFormats)
}
