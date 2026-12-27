package main

import (
	"context"
	"net/http"
	"path/filepath"

	"github.com/maya-kernel/reedwing/internal/checkup"
	"github.com/maya-kernel/reedwing/internal/keeper"
	"github.com/maya-kernel/reedwing/internal/lavalink"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/parts"
	"github.com/maya-kernel/reedwing/internal/releases"
	"github.com/maya-kernel/reedwing/internal/settings"
	"github.com/maya-kernel/reedwing/internal/tidal"
	"github.com/maya-kernel/reedwing/internal/updates"
	"github.com/maya-kernel/reedwing/internal/ytdlp"
)

const gitHubAPI = "https://api.github.com"

var (
	lavalinkReleases = releases.GitHub{
		API:        gitHubAPI,
		Repository: "lavalink-devs/Lavalink",
		// The one for Alpine, which its container uses.
		File: "Lavalink-musl.jar",
		// Reedwing speaks version 4 of its language.
		Series: "4.",
	}
	pluginReleases = releases.GitHub{
		API:        gitHubAPI,
		Repository: "lavalink-devs/youtube-source",
		File:       "youtube-plugin-{version}.jar",
	}
	cipherImage = releases.Image{Registry: "https://ghcr.io", Repository: "kikkia/yt-cipher", Tag: "master"}
	tidalImage  = releases.Image{Registry: "https://ghcr.io", Repository: "binimum/hifi-api", Tag: "main"}

	// Where the files of an image go in the folder of its version.
	cipherPlaces = map[string]string{"app": ""}
	tidalPlaces  = map[string]string{"app": "app", "usr/local/lib/python3.13/site-packages": "packages"}
)

// updateTools is what updating needs from the rest of Reedwing.
type updateTools struct {
	settings     *settings.Store
	listeners    *listeners.Listeners
	ytdlp        *ytdlp.Updater
	lavalink     *lavalink.Client
	tidalAccount *tidal.Account
	tidalSource  *tidal.Source
}

func openUpdates(environment environment, tools updateTools) (*updates.Updates, error) {
	// Songs start with yt-dlp while the others restart, so it goes first.
	all := []updates.Part{{Name: "yt-dlp", Program: tools.ytdlp}}
	for _, options := range updatableParts(environment, tools) {
		if environment.programsFolder == "" || options.StatusURL == "" {
			continue
		}
		part, err := parts.Open(options)
		if err != nil {
			return nil, err
		}
		all = append(all, updates.Part{Name: options.Name, Program: part, IsOnlyByHand: options.Name == keeper.Tidal})
	}

	return updates.Open(updates.Options{
		Path:     filepath.Join(environment.dataFolder, "updates.json"),
		Parts:    all,
		IsWeekly: func() bool { return tools.settings.Current().HasWeeklyUpdates },
		IsInUse:  func() bool { return tools.listeners.Count() > 0 },
	})
}

func updatableParts(environment environment, tools updateTools) []parts.Options {
	playThroughLavalink := func(ctx context.Context) error { return ytdlp.PlayTestSong(ctx, tools.lavalink) }
	cipher := parts.Options{
		Name:         keeper.Cipher,
		StatusURL:    environment.cipherKeeperURL,
		Newest:       cipherImage.Newest,
		Fetch:        fetchImage(cipherImage, cipherPlaces),
		Ping:         func(ctx context.Context) error { return checkup.Ping(ctx, environment.cipherURL) },
		PlayTestSong: playThroughLavalink,
	}
	plugin := parts.Options{
		Name:         keeper.Plugin,
		StatusURL:    environment.lavalinkKeeperURL,
		Newest:       pluginReleases.Newest,
		Fetch:        fetchFile(pluginReleases, keeper.PluginFile),
		Ping:         tools.lavalink.Ping,
		PlayTestSong: playThroughLavalink,
	}
	lavalink := parts.Options{
		Name:         keeper.Lavalink,
		StatusURL:    environment.lavalinkKeeperURL,
		Newest:       lavalinkReleases.Newest,
		Fetch:        fetchFile(lavalinkReleases, keeper.LavalinkFile),
		Ping:         tools.lavalink.Ping,
		PlayTestSong: playThroughLavalink,
	}
	tidal := parts.Options{
		Name:         keeper.Tidal,
		StatusURL:    addPath(environment.tidalKeeperURL, "/state"),
		Newest:       tidalImage.Newest,
		Fetch:        fetchImage(tidalImage, tidalPlaces),
		Ping:         func(ctx context.Context) error { return checkup.Ping(ctx, environment.tidalURL) },
		PlayTestSong: tools.tidalSource.PlayTestSong,
		IsThere:      func() bool { return tools.tidalAccount.State().IsPossible },
		CanPlay:      func() bool { return tools.tidalAccount.State().IsSignedIn },
	}

	all := []parts.Options{cipher, plugin, lavalink, tidal}
	for index := range all {
		all[index].SharedFolder = environment.programsFolder
	}
	return all
}

// fetch puts a version in a folder.
type fetch = func(ctx context.Context, release releases.Release, folder string) error

func fetchFile(project releases.GitHub, name string) fetch {
	return func(ctx context.Context, release releases.Release, folder string) error {
		return project.Fetch(ctx, release, folder, name)
	}
}

func fetchImage(image releases.Image, places map[string]string) fetch {
	return func(ctx context.Context, release releases.Release, folder string) error {
		return image.Fetch(ctx, release, folder, places)
	}
}

func addPath(address, path string) string {
	if address == "" {
		return ""
	}
	return address + path
}

// keep runs one of the other programs, in that program's own container.
func keep(name, programsFolder string) error {
	kept, err := keeper.Open(name, programsFolder)
	if err != nil {
		return err
	}
	stopWork := startWork(kept.Run)
	defer stopWork()
	return listen(&http.Server{Addr: keeper.Address, Handler: kept, ReadHeaderTimeout: readHeaderTimeout})
}
