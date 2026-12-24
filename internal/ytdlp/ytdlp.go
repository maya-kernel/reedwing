// Package ytdlp finds songs and fetches their audio with the yt-dlp program.
package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	// WebM first, then a plain MP4 with a small picture. YouTube's other MP4 audio is
	// cut into fragments, which some players, Windows' own among them, can't play.
	audioFormats    = "bestaudio[ext=webm]/best[ext=mp4]/bestaudio/best"
	unknownSize     = -1
	searchCount     = 5
	exitGracePeriod = 5 * time.Second
)

// Program runs yt-dlp.
type Program struct {
	path string
}

// New uses the yt-dlp at path, or the one on the PATH when it is a bare name.
func New(path string) *Program {
	return &Program{path: path}
}

type searchEntry struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Channel  string  `json:"channel"`
	Duration float64 `json:"duration"`
}

// Search looks on YouTube and returns the songs found, best first.
func (program *Program) Search(ctx context.Context, text string) ([]song.Candidate, error) {
	command := program.command(ctx, "--flat-playlist", "--dump-json", "--",
		fmt.Sprintf("ytsearch%d:%s", searchCount, text))
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("yt-dlp search: %w", err)
	}

	var candidates []song.Candidate
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var entry searchEntry
		if err := decoder.Decode(&entry); errors.Is(err, io.EOF) {
			return candidates, nil
		} else if err != nil {
			return nil, fmt.Errorf("read the yt-dlp search: %w", err)
		}

		id := song.IDFromVideo(entry.ID)
		if _, isVideo := song.VideoFromID(id); !isVideo {
			continue
		}
		candidates = append(candidates, song.Candidate{
			ID:         id,
			Title:      entry.Title,
			Artist:     entry.Channel,
			DurationMs: int64(entry.Duration * 1000),
			Source:     "youtube",
		})
	}
}

// OpenAudio starts fetching a video's best audio. yt-dlp waits by itself when
// YouTube asks it to, so the first bytes can take several seconds. The size is
// not known in advance.
func (program *Program) OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error) {
	command := program.command(ctx, "--format", audioFormats, "--output", "-", "--",
		"https://www.youtube.com/watch?v="+videoID)
	problems := &bytes.Buffer{}
	command.Stderr = problems

	output, err := command.StdoutPipe()
	if err != nil {
		return nil, 0, err
	}
	if err := command.Start(); err != nil {
		return nil, 0, fmt.Errorf("start yt-dlp: %w", err)
	}
	return &audioOutput{output: output, command: command, problems: problems}, unknownSize, nil
}

func (program *Program) command(ctx context.Context, arguments ...string) *exec.Cmd {
	common := []string{"--ignore-config", "--quiet", "--no-warnings", "--no-progress", "--no-playlist"}
	command := exec.CommandContext(ctx, program.path, append(common, arguments...)...)
	command.WaitDelay = exitGracePeriod
	return command
}

// audioOutput reads what yt-dlp prints. Its end counts as success only when the
// program says so too: a failed run also just stops printing.
type audioOutput struct {
	output   io.ReadCloser
	command  *exec.Cmd
	problems *bytes.Buffer
	exited   bool
}

func (audio *audioOutput) Read(buffer []byte) (int, error) {
	count, err := audio.output.Read(buffer)
	if !errors.Is(err, io.EOF) || audio.exited {
		return count, err
	}

	audio.exited = true
	if exitErr := audio.command.Wait(); exitErr != nil {
		return count, fmt.Errorf("yt-dlp: %w: %s", exitErr, lastLine(audio.problems.String()))
	}
	return count, io.EOF
}

func (audio *audioOutput) Close() error {
	if audio.exited {
		return nil
	}

	audio.exited = true
	audio.output.Close()
	// Stopped early on purpose, so how it exits doesn't matter.
	_ = audio.command.Process.Kill()
	_ = audio.command.Wait()
	return nil
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}
