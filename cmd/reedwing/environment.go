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

const (
	// The first link's key, from before Reedwing had more than one.
	linkKeyFile  = "key"
	adminKeyFile = "admin-key"
	minKeyLength = 16
)

// environment is what is set outside Reedwing, before it starts.
type environment struct {
	address          string
	adminAddress     string
	publicAddress    string
	dataFolder       string
	cacheMegabytes   int64
	lavalinkURL      string
	lavalinkPassword string
	cipherURL        string
	ytdlpPath        string
}

func readEnvironment() (environment, error) {
	megabytes, err := strconv.ParseInt(variable("REEDWING_CACHE_MB", "2048"), 10, 64)
	if err != nil || megabytes < 1 {
		return environment{}, errors.New("REEDWING_CACHE_MB must be a whole number above 0")
	}
	return environment{
		address:          variable("REEDWING_ADDRESS", "127.0.0.1:4680"),
		adminAddress:     variable("REEDWING_ADMIN_ADDRESS", "127.0.0.1:4681"),
		publicAddress:    variable("REEDWING_PUBLIC_ADDRESS", "http://127.0.0.1:4680"),
		dataFolder:       variable("REEDWING_DATA", "data"),
		cacheMegabytes:   megabytes,
		lavalinkURL:      strings.TrimRight(variable("LAVALINK_URL", "http://127.0.0.1:2333"), "/"),
		lavalinkPassword: variable("LAVALINK_PASSWORD", ""),
		cipherURL:        variable("CIPHER_URL", ""),
		ytdlpPath:        variable("YTDLP_PATH", "yt-dlp"),
	}, nil
}

func variable(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

// loadKey returns a saved key, making it the first time.
func loadKey(dataFolder, name string) (string, error) {
	path := filepath.Join(dataFolder, name)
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
