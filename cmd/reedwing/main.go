// Reedwing finds songs and streams them to a music player.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/maya-kernel/reedwing/internal/ytdlp"
)

const (
	version           = "0.9.0"
	readHeaderTimeout = 10 * time.Second
	// Longer than proxies keep an unused connection, so they never pick one that just closed.
	idleTimeout     = 3 * time.Minute
	maxHeaderBytes  = 32 << 10
	shutdownTimeout = 5 * time.Second
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "reedwing:", err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	environment, err := readEnvironment()
	if err != nil {
		return err
	}

	if len(arguments) == 2 && arguments[0] == "keep" {
		return keep(arguments[1], environment.programsFolder)
	}
	switch strings.Join(arguments, " ") {
	case "":
		return serve(environment)
	case "key":
		return printKey(environment.dataFolder)
	case "check":
		return checkPlayback(environment)
	default:
		return errors.New(`unknown command; use "key" to print the first link's key or "check" to play a test song`)
	}
}

func printKey(dataFolder string) error {
	key, err := loadKey(dataFolder)
	if err != nil {
		return err
	}
	fmt.Println(key)
	return nil
}

// checkPlayback tells the update scripts whether the yt-dlp in the image works.
func checkPlayback(environment environment) error {
	if err := ytdlp.PlayTestSong(context.Background(), ytdlp.New(environment.ytdlpPath).Best()); err != nil {
		return err
	}
	fmt.Println("The test song plays.")
	return nil
}

func serve(environment environment) error {
	service, err := openService(environment)
	if err != nil {
		return err
	}
	defer service.Close()

	server := &http.Server{
		Addr:              environment.address,
		Handler:           service.handler,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	slog.Info("Reedwing is ready", "version", version, "address", server.Addr)
	return listen(server)
}

// listen answers until the program is told to stop.
func listen(server *http.Server) error {
	stopped, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()

	var err error
	select {
	case err = <-failed:
	case <-stopped.Done():
	}
	return errors.Join(err, shutDown(server))
}

func shutDown(server *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		// A song still playing would keep the server open for minutes.
		return server.Close()
	}
	return nil
}
