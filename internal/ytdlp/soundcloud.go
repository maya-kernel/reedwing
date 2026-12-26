package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/maya-kernel/reedwing/internal/mp4"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	// Previews are the first half minute of songs that cost money.
	trackFormats = "bestaudio[ext=m4a][format_id!*=preview]"
	trackAddress = "https://api.soundcloud.com/tracks/soundcloud%3Atracks%3A"

	// More than two hours at SoundCloud's best quality.
	maxTrackBytes = 160 << 20
)

var errTrackSize = errors.New("the song is too large")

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

// OpenAudio fetches a song. SoundCloud sends it in fragments, which not every player can
// play, so it is put together first.
func (cloud SoundCloud) OpenAudio(ctx context.Context, trackID string) (io.ReadCloser, int64, error) {
	// yt-dlp keeps each fragment in a file while it is on its way.
	folder, err := os.MkdirTemp("", "soundcloud-")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(folder)
	command := cloud.program.current.Load().audioCommand(ctx, trackAddress+trackID, trackFormats)
	command.Dir = folder
	output, _, err := startOutput(ctx, command)
	if err != nil {
		return nil, 0, err
	}
	defer output.Close()

	fragments, err := io.ReadAll(io.LimitReader(output, maxTrackBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if len(fragments) > maxTrackBytes {
		return nil, 0, errTrackSize
	}
	file, err := mp4.Flatten(fragments)
	if err != nil {
		return nil, 0, fmt.Errorf("put a SoundCloud song together: %w", err)
	}
	return io.NopCloser(bytes.NewReader(file)), int64(len(file)), nil
}
