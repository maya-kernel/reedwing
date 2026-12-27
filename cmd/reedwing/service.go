package main

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"sync"

	"github.com/maya-kernel/reedwing/internal/admin"
	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/catalogue"
	"github.com/maya-kernel/reedwing/internal/checkup"
	"github.com/maya-kernel/reedwing/internal/covers"
	"github.com/maya-kernel/reedwing/internal/finder"
	"github.com/maya-kernel/reedwing/internal/lavalink"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/listed"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/outside"
	"github.com/maya-kernel/reedwing/internal/pages"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/server"
	"github.com/maya-kernel/reedwing/internal/settings"
	"github.com/maya-kernel/reedwing/internal/skips"
	"github.com/maya-kernel/reedwing/internal/stations"
	"github.com/maya-kernel/reedwing/internal/tidal"
	"github.com/maya-kernel/reedwing/internal/youtube"
	"github.com/maya-kernel/reedwing/internal/ytdlp"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

const (
	defaultListeners = 5
	bytesPerMegabyte = 1 << 20
)

// service is Reedwing with all its parts connected.
type service struct {
	handler http.Handler
	library *audio.Library

	stopWork func()
}

func openService(environment environment) (*service, error) {
	firstKey, err := loadKey(environment.dataFolder)
	if err != nil {
		return nil, err
	}
	account, err := admin.OpenAccount(filepath.Join(environment.dataFolder, "admin.json"))
	if err != nil {
		return nil, err
	}
	linkStore, err := links.Open(filepath.Join(environment.dataFolder, "links.json"), firstKey)
	if err != nil {
		return nil, err
	}
	settingStore, err := settings.Open(filepath.Join(environment.dataFolder, "settings.json"), settings.Settings{
		PublicAddress:    environment.publicAddress,
		MaxListeners:     defaultListeners,
		CacheMegabytes:   environment.cacheMegabytes,
		HasWeeklyUpdates: true,
	})
	if err != nil {
		return nil, err
	}

	catalogues := lavalink.New(environment.lavalinkURL, environment.lavalinkPassword)
	login, cookies, err := openYouTubeAccount(environment, catalogues)
	if err != nil {
		return nil, err
	}

	youTubeMusic := ytmusic.New()
	covers, err := covers.Open(youTubeMusic, filepath.Join(environment.dataFolder, "covers.json"))
	if err != nil {
		return nil, err
	}

	listedSongs, err := listed.Open(youTubeMusic, filepath.Join(environment.dataFolder, "songs.json"))
	if err != nil {
		return nil, err
	}

	program := ytdlp.New(environment.ytdlpPath)
	program.UseAccount(cookies)
	updater, err := ytdlp.NewUpdater(program, filepath.Join(environment.dataFolder, "yt-dlp"))
	if err != nil {
		return nil, err
	}
	tidalAccount := tidal.NewAccount(environment.tidalKeeperURL)
	tidalSource := tidal.NewSource(tidalAccount, environment.tidalURL, listedSongs)
	library, err := audio.Open(audio.Options{
		Folder:        filepath.Join(environment.dataFolder, "audio"),
		MaxBytes:      settingStore.Current().CacheMegabytes * bytesPerMegabyte,
		Quick:         catalogues,
		Better:        program.Best(),
		Small:         program.Small(),
		File:          program.Files(),
		SmallFile:     program.SmallFiles(),
		Lossless:      tidalSource,
		SoundCloud:    program.SoundCloud(),
		QuickMaxBytes: lavalink.MaxAudioBytes,
	})
	if err != nil {
		return nil, err
	}

	access, err := openOutsideAccess(environment)
	if err != nil {
		library.Close()
		return nil, err
	}

	listening := listeners.New(settingStore.Current().MaxListeners)
	programs, err := openUpdates(environment, updateTools{
		settings: settingStore, listeners: listening, ytdlp: updater,
		lavalink: catalogues, tidalAccount: tidalAccount, tidalSource: tidalSource,
	})
	if err != nil {
		library.Close()
		return nil, err
	}
	mux := http.NewServeMux()
	server.AddRoutes(mux, server.Options{
		Version:   version,
		Links:     linkStore,
		Listeners: listening,
		Settings:  settingStore,
		Finder:    finder.New(catalogues, program, program.SoundCloud()),
		Library:   library,
		Catalogue: catalogue.New(youTubeMusic, covers, listedSongs),
		Skips:     skips.New(),
		Lossless:  tidalSource,
		Stations:  stations.New(),
	})
	admin.AddRoutes(mux, admin.Options{
		Account:   account,
		Links:     linkStore,
		Listeners: listening,
		Library:   library,
		Settings:  settingStore,
		Checkup:   checkup.New(catalogues, environment.cipherURL, program.Best(), tidalAccount, tidalSource),
		Updates:   programs,
		Login:     login,
		Cookies:   cookies,
		Checker:   program,
		Tidal:     tidalAccount,
		Outside:   access,
	})
	mux.HandleFunc(outside.CheckPattern, access.AnswerCheck)
	pages.AddAssets(mux)
	stopWork := startWork(login.Run, covers.Run, listedSongs.Run, tidalAccount.Run, access.Run, programs.Run)
	return &service{handler: reply.LimitReading(mux), library: library, stopWork: stopWork}, nil
}

// openYouTubeAccount reads how Lavalink and yt-dlp are signed in, each in its own way.
func openYouTubeAccount(environment environment, catalogues *lavalink.Client) (*youtube.Login, *youtube.Cookies, error) {
	login, err := youtube.OpenLogin(catalogues, filepath.Join(environment.dataFolder, "youtube.json"), environment.lavalinkLog)
	if err != nil {
		return nil, nil, err
	}
	cookies, err := youtube.OpenCookies(filepath.Join(environment.dataFolder, "youtube-cookies.json"))
	if err != nil {
		return nil, nil, err
	}
	return login, cookies, nil
}

func openOutsideAccess(environment environment) (*outside.Access, error) {
	_, port, err := net.SplitHostPort(environment.address)
	if err != nil {
		return nil, err
	}
	return outside.Open(outside.Options{
		Path:    filepath.Join(environment.dataFolder, "outside.json"),
		Port:    port,
		Program: environment.cloudflaredPath,
	})
}

// startWork runs what goes on in the background, and returns what stops it again.
func startWork(tasks ...func(context.Context)) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	for _, task := range tasks {
		running.Go(func() { task(ctx) })
	}
	return func() {
		cancel()
		running.Wait()
	}
}

// Close stops what is still loading.
func (service *service) Close() {
	service.stopWork()
	service.library.Close()
}
