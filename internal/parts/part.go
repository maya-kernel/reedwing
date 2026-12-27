// Package parts updates the programs that run in containers of their own. Each has a
// keeper there, which runs the version that Reedwing puts in a shared folder.
package parts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"github.com/maya-kernel/reedwing/internal/keeper"
	"github.com/maya-kernel/reedwing/internal/releases"
	"github.com/maya-kernel/reedwing/internal/updates"
)

const (
	defaultLookEvery = time.Second
	// Lavalink needs more than a minute on a small computer.
	defaultStartTimeout = 4 * time.Minute
	pingTimeout         = 5 * time.Second
	songTries           = 2
	maxStatusBytes      = 64 << 10
)

// Options says how one program is updated.
type Options struct {
	// Name is also the name of its shared folder.
	Name         string
	SharedFolder string
	// StatusURL is where its keeper says what runs.
	StatusURL string

	Newest func(ctx context.Context) (releases.Release, error)
	// Fetch puts a version in a folder.
	Fetch func(ctx context.Context, release releases.Release, folder string) error

	// Ping fails until the program answers.
	Ping         func(ctx context.Context) error
	PlayTestSong func(ctx context.Context) error
	// IsThere says whether its container runs, for one that hosts can leave out. Nil means
	// always.
	IsThere func() bool
	// CanPlay says whether a test song can play at all. Nil means always.
	CanPlay func() bool
}

// Part is one program that can be updated.
type Part struct {
	options      Options
	shelf        shelf
	lookEvery    time.Duration
	startTimeout time.Duration
}

// Open prepares the program's shared folder.
func Open(options Options) (*Part, error) {
	shelf, err := openShelf(filepath.Join(options.SharedFolder, options.Name))
	if err != nil {
		return nil, fmt.Errorf("open the shared folder of %s: %w", options.Name, err)
	}
	return &Part{
		options:      options,
		shelf:        shelf,
		lookEvery:    defaultLookEvery,
		startTimeout: defaultStartTimeout,
	}, nil
}

// Version returns the version that runs, or nothing when the keeper doesn't answer.
func (part *Part) Version(ctx context.Context) string {
	// Looking for a container that isn't there takes seconds.
	if part.options.IsThere != nil && !part.options.IsThere() {
		return ""
	}
	status, err := part.status(ctx)
	if err != nil {
		return ""
	}
	return status.Versions[part.options.Name]
}

// Update tries the newest version, and goes back if it doesn't play a song.
func (part *Part) Update(ctx context.Context, minAge time.Duration) (updates.Result, error) {
	if part.options.CanPlay != nil && !part.options.CanPlay() {
		return updates.NotInUse, nil
	}
	status, err := part.status(ctx)
	if err != nil {
		return updates.Failed, err
	}
	current := status.Versions[part.options.Name]
	if current == "" {
		return updates.Failed, errors.New("its keeper doesn't know the version")
	}

	release, err := part.options.Newest(ctx)
	if err != nil {
		return updates.Failed, err
	}
	if releases.Compare(release.Version, current) <= 0 {
		return updates.AlreadyNewest, nil
	}
	if release.IsYoungerThan(minAge) {
		return updates.TooNew, nil
	}
	return part.replace(ctx, current, release)
}

func (part *Part) replace(ctx context.Context, current string, release releases.Release) (updates.Result, error) {
	err := part.shelf.add(release.Version, func(folder string) error {
		return part.options.Fetch(ctx, release, folder)
	})
	if err != nil {
		return updates.Failed, err
	}

	if err := part.tryOut(ctx, release.Version); err != nil {
		result := updates.Broken
		if ctx.Err() != nil {
			result = updates.Failed
		}
		return result, errors.Join(fmt.Errorf("version %s: %w", release.Version, err), part.goBack(ctx, current))
	}
	slog.Info("updated", "part", part.options.Name, "version", release.Version, "from", current)
	return updates.Updated, errors.Join(part.shelf.keep(), part.shelf.tidy())
}

func (part *Part) tryOut(ctx context.Context, version string) error {
	if err := part.shelf.try(version); err != nil {
		return err
	}
	if err := part.waitUntilRunning(ctx, version); err != nil {
		return err
	}

	var err error
	for range songTries {
		if err = part.options.PlayTestSong(ctx); err == nil {
			return nil
		}
	}
	return err
}

// goBack also works while Reedwing is stopping: then it leaves the rest to the keeper.
func (part *Part) goBack(ctx context.Context, version string) error {
	if err := part.shelf.goBack(); err != nil {
		return err
	}
	if err := part.waitUntilRunning(ctx, version); err != nil {
		return fmt.Errorf("go back to %s: %w", version, err)
	}
	return part.shelf.tidy()
}

func (part *Part) waitUntilRunning(ctx context.Context, version string) error {
	ctx, cancel := context.WithTimeout(ctx, part.startTimeout)
	defer cancel()
	for {
		err := part.checkRunning(ctx, version)
		if err == nil {
			return nil
		}
		select {
		case <-time.After(part.lookEvery):
		case <-ctx.Done():
			return fmt.Errorf("it didn't start: %w", err)
		}
	}
}

func (part *Part) checkRunning(ctx context.Context, version string) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	status, err := part.status(ctx)
	if err != nil {
		return err
	}
	if !status.IsRunning || status.Versions[part.options.Name] != version {
		return errors.New("its keeper hasn't started it")
	}
	return part.options.Ping(ctx)
}

func (part *Part) status(ctx context.Context) (keeper.Status, error) {
	var status keeper.Status
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, part.options.StatusURL, nil)
	if err != nil {
		return status, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return status, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return status, fmt.Errorf("its keeper answered %d", response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxStatusBytes)).Decode(&status); err != nil {
		return status, fmt.Errorf("read its keeper's answer: %w", err)
	}
	return status, nil
}
