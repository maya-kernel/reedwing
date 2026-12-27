// Package keeper runs one of the programs Reedwing depends on, inside that program's own
// container. Reedwing says in a shared folder which version to run. This way it needs no
// control over Docker, which would be control over the whole computer.
package keeper

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/maya-kernel/reedwing/internal/releases"
)

const (
	// Address is where a keeper answers.
	Address = ":26801"
	// VersionFile is in each part's folder and names the version to run, which has a
	// folder of its own beside it. Without this file, the version in the image runs.
	VersionFile = "version"

	defaultLookEvery    = 2 * time.Second
	defaultRestartPause = 5 * time.Second
	// Docker waits ten seconds.
	exitPatience = 8 * time.Second
)

// Versions says which version each part of a program has.
type Versions map[string]string

// Status is what Reedwing can ask a keeper.
type Status struct {
	Versions  Versions `json:"versions"`
	IsRunning bool     `json:"isRunning"`
}

// Keeper keeps one program running. It is safe for concurrent use.
type Keeper struct {
	folder       string
	program      program
	lookEvery    time.Duration
	restartPause time.Duration

	mutex  sync.Mutex
	status Status
}

func newKeeper(folder string, program program) *Keeper {
	return &Keeper{
		folder:       folder,
		program:      program,
		lookEvery:    defaultLookEvery,
		restartPause: defaultRestartPause,
	}
}

// ServeHTTP answers with the status.
func (keeper *Keeper) ServeHTTP(writer http.ResponseWriter, _ *http.Request) {
	keeper.mutex.Lock()
	status := keeper.status
	keeper.mutex.Unlock()

	writer.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(writer).Encode(status); err != nil {
		slog.Debug("could not send the status", "error", err)
	}
}

// Run keeps the program running until the context ends.
func (keeper *Keeper) Run(ctx context.Context) {
	for ctx.Err() == nil {
		versions := keeper.wantedVersions()
		hasNewVersions := keeper.runUntilChanged(ctx, versions)
		if !hasNewVersions {
			pause(ctx, keeper.restartPause)
		}
	}
}

// runUntilChanged returns true when it stopped the program because other versions are
// wanted, and false when the program stopped by itself.
func (keeper *Keeper) runUntilChanged(ctx context.Context, versions Versions) bool {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	hasStopped := make(chan struct{})
	go func() {
		defer close(hasStopped)
		keeper.runOnce(ctx, versions)
	}()

	looks := time.NewTicker(keeper.lookEvery)
	defer looks.Stop()
	for {
		select {
		case <-hasStopped:
			return false
		case <-looks.C:
			if !maps.Equal(keeper.wantedVersions(), versions) {
				stop()
				<-hasStopped
				return true
			}
		}
	}
}

func (keeper *Keeper) runOnce(ctx context.Context, versions Versions) {
	startup := keeper.program.launch(versions)
	command := exec.CommandContext(ctx, startup.program, startup.arguments...)
	command.Dir = startup.folder
	command.Env = append(os.Environ(), startup.environment...)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	command.Cancel = func() error { return askToExit(command.Process) }
	command.WaitDelay = exitPatience

	slog.Info("starting", "versions", versions)
	if err := command.Start(); err != nil {
		slog.Error("could not start", "versions", versions, "error", err)
		keeper.setStatus(Status{Versions: versions})
		return
	}
	keeper.setStatus(Status{Versions: versions, IsRunning: true})
	err := command.Wait()
	keeper.setStatus(Status{Versions: versions})
	if ctx.Err() == nil {
		slog.Warn("it stopped by itself", "versions", versions, "error", err)
	}
}

func (keeper *Keeper) setStatus(status Status) {
	keeper.mutex.Lock()
	defer keeper.mutex.Unlock()
	keeper.status = status
}

func (keeper *Keeper) wantedVersions() Versions {
	versions := Versions{}
	for part, included := range keeper.program.included {
		versions[part] = included
		if added := addedVersion(filepath.Join(keeper.folder, part)); added != "" &&
			releases.Compare(added, included) > 0 {
			versions[part] = added
		}
	}
	return versions
}

// addedVersion is empty when the part has none that can be used.
func addedVersion(partFolder string) string {
	content, err := os.ReadFile(filepath.Join(partFolder, VersionFile))
	version := strings.TrimSpace(string(content))
	if err != nil || !releases.IsNumbered(version) {
		return ""
	}
	if _, err := os.Stat(filepath.Join(partFolder, version)); err != nil {
		return ""
	}
	return version
}

func askToExit(process *os.Process) error {
	if err := process.Signal(syscall.SIGTERM); err != nil {
		// Windows has no such signal.
		return process.Kill()
	}
	return nil
}

func pause(ctx context.Context, length time.Duration) {
	timer := time.NewTimer(length)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}
