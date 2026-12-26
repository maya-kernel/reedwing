// Package ytdlp finds songs and fetches their audio with the yt-dlp program.
package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	// WebM first, then a plain MP4 with a small picture. YouTube's other MP4 audio is
	// cut into fragments, which some players, Windows' own among them, can't play.
	bestFormats = "bestaudio[ext=webm]/best[ext=mp4]/bestaudio/best"
	// About 50 kbit/s, where YouTube's best is about 125. Below 40 is for speech.
	smallFormats = "worstaudio[ext=webm][abr>=40]/" + bestFormats

	unknownSize     = -1
	searchCount     = 5
	exitGracePeriod = 5 * time.Second
)

// Program runs yt-dlp. An update can replace the copy it runs at any time.
type Program struct {
	current atomic.Pointer[installation]
}

// installation is one copy of yt-dlp.
type installation struct {
	version string
	command []string
	// folder holds a copy added by an update. It is empty for the one Reedwing
	// came with.
	folder string
}

// New uses the yt-dlp at path, or the one on the PATH when it is a bare name.
func New(path string) *Program {
	program := &Program{}
	program.current.Store(&installation{command: []string{path}})
	return program
}

// Audio fetches videos' audio in one size.
type Audio struct {
	program *Program
	formats string
}

// Best fetches the best audio there is.
func (program *Program) Best() Audio {
	return Audio{program: program, formats: bestFormats}
}

// Small fetches audio that uses less than half the data.
func (program *Program) Small() Audio {
	return Audio{program: program, formats: smallFormats}
}

type searchEntry struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Channel  string  `json:"channel"`
	Duration float64 `json:"duration"`
}

// Search looks on YouTube and returns the songs found, best first.
func (program *Program) Search(ctx context.Context, text string) ([]song.Candidate, error) {
	command := program.current.Load().run(ctx, "--flat-playlist", "--dump-json", "--",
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

// OpenAudio starts fetching a video's audio. yt-dlp waits by itself when YouTube
// asks it to, so the first bytes can take several seconds. The size is not known in
// advance.
func (audio Audio) OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error) {
	return audio.program.current.Load().openAudio(ctx, videoID, audio.formats)
}

func (installation *installation) openAudio(ctx context.Context, videoID, formats string) (io.ReadCloser, int64, error) {
	command := installation.run(ctx, "--format", formats, "--output", "-", "--",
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

func (installation *installation) run(ctx context.Context, arguments ...string) *exec.Cmd {
	common := []string{"--ignore-config", "--quiet", "--no-warnings", "--no-progress", "--no-playlist"}
	command := installation.start(ctx, append(common, arguments...)...)
	command.WaitDelay = exitGracePeriod
	return command
}

func (installation *installation) start(ctx context.Context, arguments ...string) *exec.Cmd {
	line := append(append([]string{}, installation.command...), arguments...)
	command := exec.CommandContext(ctx, line[0], line[1:]...)
	if installation.folder != "" {
		command.Env = append(os.Environ(), "PYTHONPATH="+installation.folder)
	}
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
