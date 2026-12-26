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

	videoAddress = "https://www.youtube.com/watch?v="

	unknownSize     = -1
	searchCount     = 5
	exitGracePeriod = 5 * time.Second
)

// Program runs yt-dlp. An update can replace the copy it runs at any time.
type Program struct {
	current atomic.Pointer[installation]
	// account is nil when there can't be one.
	account Account
}

// installation is one copy of yt-dlp.
type installation struct {
	version string
	command []string
	// folder holds a copy added by an update. It is empty for the one Reedwing
	// came with.
	folder string
	// cookiePath is only set for a run that uses the account.
	cookiePath string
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
	var candidates []song.Candidate
	err := search(ctx, program, "ytsearch", text, func(entry searchEntry) {
		id := song.IDFromVideo(entry.ID)
		if _, isVideo := song.VideoFromID(id); !isVideo {
			return
		}
		candidates = append(candidates, song.Candidate{
			ID:         id,
			Title:      entry.Title,
			Artist:     entry.Channel,
			DurationMs: int64(entry.Duration * 1000),
			Source:     "youtube",
		})
	})
	return candidates, err
}

// search hands over each entry yt-dlp finds.
func search[Entry any](ctx context.Context, program *Program, place, text string, add func(Entry)) error {
	command := program.current.Load().run(ctx, "--flat-playlist", "--dump-json", "--",
		fmt.Sprintf("%s%d:%s", place, searchCount, text))
	output, err := command.Output()
	if err != nil {
		return fmt.Errorf("yt-dlp search: %w", err)
	}

	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var entry Entry
		if err := decoder.Decode(&entry); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return fmt.Errorf("read the yt-dlp search: %w", err)
		}
		add(entry)
	}
}

// OpenAudio starts fetching a video's audio. yt-dlp waits by itself when YouTube
// asks it to, so the first bytes can take several seconds.
func (audio Audio) OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error) {
	return audio.program.open(func(installed *installation) (io.ReadCloser, int64, error) {
		return installed.openAudio(ctx, videoID, audio.formats)
	})
}

func (installation *installation) openAudio(ctx context.Context, videoID, formats string) (io.ReadCloser, int64, error) {
	command := installation.audioCommand(ctx, videoAddress+videoID, formats)
	output, size, err := startOutput(ctx, command)
	if err != nil {
		return nil, 0, err
	}
	return output, size, nil
}

// audioCommand prints the size with the remarks. Knowing it, a long recording can play
// before all of it has arrived.
func (installation *installation) audioCommand(ctx context.Context, address, formats string) *exec.Cmd {
	return installation.run(ctx, "--print", "before_dl:%(filesize)s", "--format", formats, "--output", "-", "--", address)
}

func (installation *installation) run(ctx context.Context, arguments ...string) *exec.Cmd {
	common := []string{"--ignore-config", "--quiet", "--no-warnings", "--no-progress", "--no-playlist"}
	command := installation.start(ctx, append(common, arguments...)...)
	command.WaitDelay = exitGracePeriod
	return command
}

func (installation *installation) start(ctx context.Context, arguments ...string) *exec.Cmd {
	line := append([]string{}, installation.command...)
	if installation.cookiePath != "" {
		line = append(line, "--cookies", installation.cookiePath)
	}
	line = append(line, arguments...)
	command := exec.CommandContext(ctx, line[0], line[1:]...)
	if installation.folder != "" {
		command.Env = append(os.Environ(), "PYTHONPATH="+installation.folder)
	}
	return command
}
