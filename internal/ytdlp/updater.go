package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/maya-kernel/reedwing/internal/releases"
	"github.com/maya-kernel/reedwing/internal/updates"
)

const (
	packageURL       = "https://pypi.org/pypi/yt-dlp/json"
	unfinishedFolder = "unfinished"
)

// tools does the updater's work outside this program.
type tools interface {
	Newest(ctx context.Context) (releases.Release, error)
	Install(ctx context.Context, version, folder string) error
	// Version is empty when a copy doesn't run.
	Version(ctx context.Context, installed *installation) string
	PlayTestSong(ctx context.Context, installed *installation) error
}

// Updater adds newer copies of yt-dlp next to the one Reedwing came with. A copy is
// only used once it has played a test song.
type Updater struct {
	program *Program
	folder  string
	tools   tools
}

// NewUpdater switches the program to the newest copy in folder, if that is newer than
// the one Reedwing came with.
func NewUpdater(program *Program, folder string) (*Updater, error) {
	return newUpdater(program, folder, pythonTools{})
}

func newUpdater(program *Program, folder string, tools tools) (*Updater, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}

	updater := &Updater{program: program, folder: folder, tools: tools}
	included := *program.current.Load()
	included.version = tools.Version(context.Background(), &included)
	program.current.Store(&included)
	return updater, updater.useNewestCopy()
}

// Version returns the version in use, or nothing when yt-dlp doesn't run.
func (updater *Updater) Version(context.Context) string {
	return updater.program.current.Load().version
}

// Update switches to the newest version if it plays a test song.
func (updater *Updater) Update(ctx context.Context, minAge time.Duration) (updates.Result, error) {
	release, err := updater.tools.Newest(ctx)
	if err != nil {
		return updates.Failed, err
	}
	version := release.Version
	if releases.Compare(version, updater.program.current.Load().version) <= 0 {
		return updates.AlreadyNewest, nil
	}
	if release.IsYoungerThan(minAge) {
		return updates.TooNew, nil
	}

	unfinished := filepath.Join(updater.folder, unfinishedFolder)
	if err := os.RemoveAll(unfinished); err != nil {
		return updates.Failed, err
	}
	defer os.RemoveAll(unfinished)
	if err := updater.tools.Install(ctx, version, unfinished); err != nil {
		return updates.Failed, err
	}
	if err := updater.tools.PlayTestSong(ctx, copyIn(unfinished, version)); err != nil {
		return updates.Broken, fmt.Errorf("version %s: %w", version, err)
	}

	finished := filepath.Join(updater.folder, version)
	if err := os.Rename(unfinished, finished); err != nil {
		return updates.Failed, err
	}
	// The copy used until now stays until the next start: songs may still be loading
	// with it.
	updater.program.current.Store(copyIn(finished, version))
	slog.Info("updated", "part", "yt-dlp", "version", version)
	return updates.Updated, nil
}

// useNewestCopy skips copies that don't run, as after a change of Python version, and
// deletes the ones that are no longer needed.
func (updater *Updater) useNewestCopy() error {
	entries, err := os.ReadDir(updater.folder)
	if err != nil {
		return err
	}

	newest := updater.program.current.Load()
	for _, entry := range entries {
		version := entry.Name()
		if !releases.IsNumbered(version) || releases.Compare(version, newest.version) <= 0 {
			continue
		}
		if copied := copyIn(filepath.Join(updater.folder, version), version); updater.tools.Version(context.Background(), copied) != "" {
			newest = copied
		}
	}
	updater.program.current.Store(newest)

	var problems error
	for _, entry := range entries {
		path := filepath.Join(updater.folder, entry.Name())
		if path != newest.folder {
			problems = errors.Join(problems, os.RemoveAll(path))
		}
	}
	return problems
}

func copyIn(folder, version string) *installation {
	return &installation{
		version: version,
		command: []string{"python", "-m", "yt_dlp"},
		folder:  folder,
	}
}

// pythonTools gets yt-dlp from the Python package index, with pip.
type pythonTools struct{}

func (pythonTools) Newest(ctx context.Context) (releases.Release, error) {
	return releases.NewestOnPyPI(ctx, packageURL)
}

func (pythonTools) Install(ctx context.Context, version, folder string) error {
	command := exec.CommandContext(ctx, "python", "-m", "pip", "install", "--quiet", "--no-cache-dir",
		"--disable-pip-version-check", "--target", folder, "yt-dlp[default]=="+version)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("pip: %w: %s", err, lastLine(string(output)))
	}
	return nil
}
