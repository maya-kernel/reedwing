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
	version           = "0.2.0"
	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 5 * time.Second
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

	switch strings.Join(arguments, " ") {
	case "":
		return serve(environment)
	case "key":
		return printKey(environment.dataFolder, linkKeyFile)
	case "admin":
		return printKey(environment.dataFolder, adminKeyFile)
	case "check":
		return checkPlayback(environment)
	default:
		return errors.New(`unknown command; use "admin" to print the admin page's key, ` +
			`"key" to print the first link's key or "check" to play a test song`)
	}
}

func printKey(dataFolder, name string) error {
	key, err := loadKey(dataFolder, name)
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

	public := newHTTPServer(environment.address, service.public)
	admin := newHTTPServer(environment.adminAddress, service.admin)
	stopped, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 2)
	go func() { failed <- public.ListenAndServe() }()
	go func() { failed <- admin.ListenAndServe() }()
	slog.Info("Reedwing is ready", "version", version, "address", public.Addr, "admin", admin.Addr)

	select {
	case err = <-failed:
	case <-stopped.Done():
	}
	return errors.Join(err, shutDown(admin), shutDown(public))
}

func newHTTPServer(address string, handler http.Handler) *http.Server {
	return &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: readHeaderTimeout}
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
