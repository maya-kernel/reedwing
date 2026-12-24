// Reedwing finds songs and streams them to a music player.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/finder"
	"github.com/maya-kernel/reedwing/internal/lavalink"
	"github.com/maya-kernel/reedwing/internal/server"
	"github.com/maya-kernel/reedwing/internal/ytdlp"
)

const (
	version           = "0.1.0"
	minKeyLength      = 16
	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 5 * time.Second
	bytesPerMegabyte  = 1 << 20

	// The first video ever put on YouTube, 19 seconds long.
	checkVideoID  = "jNQXAC9IVRw"
	checkMinBytes = 50_000
	checkTimeout  = time.Minute
)

type settings struct {
	address          string
	dataFolder       string
	cacheMegabytes   int64
	lavalinkURL      string
	lavalinkPassword string
	ytdlpPath        string
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "reedwing:", err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	settings, err := readSettings()
	if err != nil {
		return err
	}

	switch strings.Join(arguments, " ") {
	case "":
		return serve(settings)
	case "key":
		return printKey(settings)
	case "check":
		return checkPlayback(settings)
	default:
		return errors.New(`unknown command; use "key" to print your key or "check" to play a test song`)
	}
}

func printKey(settings settings) error {
	key, err := loadKey(settings.dataFolder)
	if err != nil {
		return err
	}
	fmt.Println(key)
	return nil
}

// checkPlayback fetches a short video with yt-dlp, to tell a working version from
// a broken one.
func checkPlayback(settings settings) error {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	sound, _, err := ytdlp.New(settings.ytdlpPath).OpenAudio(ctx, checkVideoID)
	if err != nil {
		return err
	}
	defer sound.Close()

	size, err := io.Copy(io.Discard, sound)
	if err != nil {
		return err
	}
	if size < checkMinBytes {
		return fmt.Errorf("the test song had only %d bytes", size)
	}
	fmt.Println("The test song plays.")
	return nil
}

func serve(settings settings) error {
	key, err := loadKey(settings.dataFolder)
	if err != nil {
		return err
	}
	catalogues := lavalink.New(settings.lavalinkURL, settings.lavalinkPassword)
	program := ytdlp.New(settings.ytdlpPath)
	library, err := audio.Open(audio.Options{
		Folder:        filepath.Join(settings.dataFolder, "audio"),
		MaxBytes:      settings.cacheMegabytes * bytesPerMegabyte,
		Quick:         catalogues,
		Better:        program,
		QuickMaxBytes: lavalink.MaxAudioBytes,
	})
	if err != nil {
		return err
	}
	defer library.Close()

	httpServer := &http.Server{
		Addr: settings.address,
		Handler: server.New(server.Options{
			Version: version,
			Key:     key,
			Finder:  finder.New(catalogues, program),
			Library: library,
		}),
		ReadHeaderTimeout: readHeaderTimeout,
	}

	stopped, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() { failed <- httpServer.ListenAndServe() }()
	slog.Info("Reedwing is ready", "version", version, "address", settings.address)

	select {
	case err := <-failed:
		return err
	case <-stopped.Done():
	}

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		// A song still playing would keep the server open for minutes.
		return httpServer.Close()
	}
	return nil
}

func readSettings() (settings, error) {
	megabytes, err := strconv.ParseInt(environment("REEDWING_CACHE_MB", "2048"), 10, 64)
	if err != nil || megabytes < 1 {
		return settings{}, errors.New("REEDWING_CACHE_MB must be a whole number above 0")
	}
	return settings{
		address:          environment("REEDWING_ADDRESS", "127.0.0.1:4680"),
		dataFolder:       environment("REEDWING_DATA", "data"),
		cacheMegabytes:   megabytes,
		lavalinkURL:      strings.TrimRight(environment("LAVALINK_URL", "http://127.0.0.1:2333"), "/"),
		lavalinkPassword: environment("LAVALINK_PASSWORD", ""),
		ytdlpPath:        environment("YTDLP_PATH", "yt-dlp"),
	}, nil
}

// loadKey returns the saved key, making one on the first start.
func loadKey(dataFolder string) (string, error) {
	path := filepath.Join(dataFolder, "key")
	saved, err := os.ReadFile(path)
	if err == nil {
		key := strings.TrimSpace(string(saved))
		if len(key) < minKeyLength {
			return "", fmt.Errorf("the key in %s is too short; delete the file to get a new one", path)
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	if err := os.MkdirAll(dataFolder, 0o700); err != nil {
		return "", err
	}
	key := rand.Text()
	return key, os.WriteFile(path, []byte(key+"\n"), 0o600)
}

func environment(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
