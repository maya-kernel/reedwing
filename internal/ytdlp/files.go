package ytdlp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/maya-kernel/reedwing/internal/mp4"
)

const (
	fileFormats = "bestaudio[ext=m4a]"
	// About 50 kbit/s, which few songs have.
	smallFileFormats = "worstaudio[ext=m4a][abr>=40]/" + fileFormats

	// The whole song is in memory while it is put together. This is more than two hours
	// at the best quality.
	maxFileBytes = 160 << 20
)

var errFileSize = errors.New("the song is too large")

// Files fetches videos' audio as ordinary M4A files. They take longer than Audio, but
// have room for a cover and lyrics, and play nearly everywhere.
type Files struct {
	program *Program
	formats string
}

// Files fetches the best M4A there is.
func (program *Program) Files() Files {
	return Files{program: program, formats: fileFormats}
}

// SmallFiles fetches a smaller M4A where there is one.
func (program *Program) SmallFiles() Files {
	return Files{program: program, formats: smallFileFormats}
}

// OpenAudio fetches a video's audio.
func (files Files) OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error) {
	return files.program.open(func(installed *installation) (io.ReadCloser, int64, error) {
		return installed.openWhole(ctx, videoAddress+videoID, files.formats)
	})
}

// openWhole puts a song together that arrives in fragments, which not every player can
// play.
func (installation *installation) openWhole(ctx context.Context, address, formats string) (io.ReadCloser, int64, error) {
	// yt-dlp can keep each fragment in a file while it is on its way.
	folder, err := os.MkdirTemp("", "song-")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(folder)
	command := installation.audioCommand(ctx, address, formats)
	command.Dir = folder
	output, size, err := startOutput(ctx, command)
	if err != nil {
		return nil, 0, err
	}
	defer output.Close()
	if size > maxFileBytes {
		return nil, 0, errFileSize
	}

	fragments, err := io.ReadAll(io.LimitReader(output, maxFileBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if len(fragments) > maxFileBytes {
		return nil, 0, errFileSize
	}
	file, err := mp4.Flatten(fragments)
	if err != nil {
		return nil, 0, fmt.Errorf("put a song together: %w", err)
	}
	return io.NopCloser(bytes.NewReader(file)), int64(len(file)), nil
}
