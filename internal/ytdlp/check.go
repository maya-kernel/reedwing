package ytdlp

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	// The first video ever put on YouTube, 19 seconds long.
	testVideoID    = "jNQXAC9IVRw"
	testMinBytes   = 50_000
	testTimeout    = time.Minute
	versionTimeout = 20 * time.Second
)

// AudioSource fetches a video's audio.
type AudioSource interface {
	OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error)
}

// PlayTestSong fetches a short video, to tell a working source from a broken one.
func PlayTestSong(ctx context.Context, source AudioSource) error {
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	sound, _, err := source.OpenAudio(ctx, testVideoID)
	if err != nil {
		return err
	}
	defer sound.Close()

	// Enough to know that it works; Lavalink never says where a song ends.
	size, err := io.CopyN(io.Discard, sound, testMinBytes)
	if err != nil {
		return fmt.Errorf("the test song stopped after %d bytes: %w", size, err)
	}
	return nil
}

func (pythonTools) PlayTestSong(ctx context.Context, installed *installation) error {
	return PlayTestSong(ctx, installed)
}

func (pythonTools) Version(ctx context.Context, installed *installation) string {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	output, err := installed.start(ctx, "--ignore-config", "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

// OpenAudio lets one copy be tested before it is used.
func (installation *installation) OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error) {
	return installation.openAudio(ctx, videoID, bestFormats)
}
