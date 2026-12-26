package ytdlp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	newestVersionURL = "https://pypi.org/pypi/yt-dlp/json"
	maxReplyBytes    = 32 << 20
	updateTimeout    = 5 * time.Minute
	unfinishedFolder = "unfinished"
)

var versionPattern = regexp.MustCompile(`^\d{4}(\.\d{1,8}){2,3}$`)

// UpdateResult is how the last update ended.
type UpdateResult string

const (
	NoUpdate      UpdateResult = ""
	Updated       UpdateResult = "updated"
	AlreadyNewest UpdateResult = "newest"
	// VersionBroken means the new version was tried and thrown away.
	VersionBroken UpdateResult = "broken"
	UpdateFailed  UpdateResult = "failed"
)

// UpdateState is what the admin page shows about yt-dlp.
type UpdateState struct {
	Version   string       `json:"version"`
	IsRunning bool         `json:"isRunning"`
	Result    UpdateResult `json:"result"`
}

// tools does the updater's work outside this program.
type tools interface {
	Newest(ctx context.Context) (string, error)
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

	ctx     context.Context
	stop    context.CancelFunc
	running sync.WaitGroup

	mutex     sync.Mutex
	isRunning bool
	result    UpdateResult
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

	ctx, stop := context.WithCancel(context.Background())
	updater := &Updater{program: program, folder: folder, tools: tools, ctx: ctx, stop: stop}
	included := *program.current.Load()
	included.version = tools.Version(ctx, &included)
	program.current.Store(&included)
	return updater, updater.useNewestCopy()
}

// Close stops an update that is still running.
func (updater *Updater) Close() {
	updater.stop()
	updater.running.Wait()
}

// State returns the version in use and how the last update went.
func (updater *Updater) State() UpdateState {
	updater.mutex.Lock()
	defer updater.mutex.Unlock()
	return UpdateState{
		Version:   updater.program.current.Load().version,
		IsRunning: updater.isRunning,
		Result:    updater.result,
	}
}

// Start begins an update, unless one is running already. It returns at once.
func (updater *Updater) Start() {
	updater.mutex.Lock()
	defer updater.mutex.Unlock()
	if updater.isRunning || updater.ctx.Err() != nil {
		return
	}

	updater.isRunning = true
	updater.result = NoUpdate
	updater.running.Go(func() {
		result, err := updater.update()
		if err != nil {
			slog.Warn("could not update yt-dlp", "error", err)
		}

		updater.mutex.Lock()
		defer updater.mutex.Unlock()
		updater.isRunning = false
		updater.result = result
	})
}

func (updater *Updater) update() (UpdateResult, error) {
	ctx, cancel := context.WithTimeout(updater.ctx, updateTimeout)
	defer cancel()

	version, err := updater.tools.Newest(ctx)
	if err != nil {
		return UpdateFailed, err
	}
	if compareVersions(version, updater.program.current.Load().version) <= 0 {
		return AlreadyNewest, nil
	}

	unfinished := filepath.Join(updater.folder, unfinishedFolder)
	if err := os.RemoveAll(unfinished); err != nil {
		return UpdateFailed, err
	}
	defer os.RemoveAll(unfinished)
	if err := updater.tools.Install(ctx, version, unfinished); err != nil {
		return UpdateFailed, err
	}
	if err := updater.tools.PlayTestSong(ctx, copyIn(unfinished, version)); err != nil {
		return VersionBroken, fmt.Errorf("version %s: %w", version, err)
	}

	finished := filepath.Join(updater.folder, version)
	if err := os.Rename(unfinished, finished); err != nil {
		return UpdateFailed, err
	}
	// The copy used until now stays until the next start: songs may still be loading
	// with it.
	updater.program.current.Store(copyIn(finished, version))
	slog.Info("updated yt-dlp", "version", version)
	return Updated, nil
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
		if !versionPattern.MatchString(version) || compareVersions(version, newest.version) <= 0 {
			continue
		}
		if copied := copyIn(filepath.Join(updater.folder, version), version); updater.tools.Version(updater.ctx, copied) != "" {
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

// compareVersions orders versions such as 2026.12.12 by their numbers.
func compareVersions(left, right string) int {
	return slices.CompareFunc(strings.Split(left, "."), strings.Split(right, "."), func(left, right string) int {
		leftNumber, _ := strconv.Atoi(left)
		rightNumber, _ := strconv.Atoi(right)
		return cmp.Compare(leftNumber, rightNumber)
	})
}

// pythonTools gets yt-dlp from the Python package index, with pip.
type pythonTools struct{}

func (pythonTools) Newest(ctx context.Context) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, newestVersionURL, nil)
	if err != nil {
		return "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the package index answered %d", response.StatusCode)
	}

	var reply struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxReplyBytes)).Decode(&reply); err != nil {
		return "", fmt.Errorf("read the newest version: %w", err)
	}
	if !versionPattern.MatchString(reply.Info.Version) {
		return "", errors.New("the package index sent a version that makes no sense")
	}
	return reply.Info.Version, nil
}

func (pythonTools) Install(ctx context.Context, version, folder string) error {
	command := exec.CommandContext(ctx, "python", "-m", "pip", "install", "--quiet", "--no-cache-dir",
		"--disable-pip-version-check", "--target", folder, "yt-dlp[default]=="+version)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("pip: %w: %s", err, lastLine(string(output)))
	}
	return nil
}
