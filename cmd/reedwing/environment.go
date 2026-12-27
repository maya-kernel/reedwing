package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const minKeyLength = 16

// environment is what is set outside Reedwing, before it starts.
type environment struct {
	address          string
	publicAddress    string
	dataFolder       string
	cacheMegabytes   int64
	lavalinkURL      string
	lavalinkPassword string
	// lavalinkLog is empty when Reedwing can't read it.
	lavalinkLog string
	cipherURL   string
	ytdlpPath   string
	// programsFolder is shared with the other containers. Their keepers run the versions
	// that Reedwing puts there. Without it, only yt-dlp can be updated.
	programsFolder    string
	lavalinkKeeperURL string
	cipherKeeperURL   string
	// tidalURL is hifi-api, and tidalKeeperURL what signs it in. Its container is optional.
	tidalURL       string
	tidalKeeperURL string
	// cloudflaredPath is the program that runs a Cloudflare Tunnel.
	cloudflaredPath string
}

func readEnvironment() (environment, error) {
	megabytes, err := strconv.ParseInt(variable("REEDWING_CACHE_MB", "2048"), 10, 64)
	if err != nil || megabytes < 1 {
		return environment{}, errors.New("REEDWING_CACHE_MB must be a whole number above 0")
	}
	return environment{
		address:           variable("REEDWING_ADDRESS", "127.0.0.1:26800"),
		publicAddress:     variable("REEDWING_PUBLIC_ADDRESS", "http://127.0.0.1:26800"),
		dataFolder:        variable("REEDWING_DATA", "data"),
		cacheMegabytes:    megabytes,
		lavalinkURL:       strings.TrimRight(variable("LAVALINK_URL", "http://127.0.0.1:2333"), "/"),
		lavalinkPassword:  variable("LAVALINK_PASSWORD", ""),
		lavalinkLog:       variable("LAVALINK_LOG", ""),
		cipherURL:         variable("CIPHER_URL", ""),
		ytdlpPath:         variable("YTDLP_PATH", "yt-dlp"),
		programsFolder:    variable("REEDWING_PROGRAMS", ""),
		lavalinkKeeperURL: variable("LAVALINK_KEEPER_URL", ""),
		cipherKeeperURL:   variable("CIPHER_KEEPER_URL", ""),
		tidalURL:          variable("TIDAL_URL", ""),
		tidalKeeperURL:    variable("TIDAL_KEEPER_URL", ""),
		cloudflaredPath:   variable("CLOUDFLARED_PATH", "cloudflared"),
	}, nil
}

func variable(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

// loadKey returns the first link's key, making it the first time.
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
