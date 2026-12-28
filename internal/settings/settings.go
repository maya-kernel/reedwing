// Package settings keeps what the host can change on the admin page.
package settings

import (
	"errors"
	"net/url"
	"strings"
	"sync"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/jsonfile"
)

const (
	maxListenersLimit = 100
	minCacheMegabytes = 100
	maxCacheMegabytes = 1_000_000
)

var (
	ErrAddress   = errors.New("the address must start with http:// or https:// and have no path")
	ErrListeners = errors.New("the number of listeners must be from 1 to 100")
	ErrCache     = errors.New("the space for songs must be from 0.1 to 1000 GB")
)

// Settings is everything the host can change.
type Settings struct {
	// PublicAddress is where people open the public page.
	PublicAddress  string `json:"publicAddress"`
	MaxListeners   int    `json:"maxListeners"`
	CacheMegabytes int64  `json:"cacheMegabytes"`
	// HasWeeklyUpdates lets Reedwing update the programs it depends on by itself.
	HasWeeklyUpdates bool `json:"hasWeeklyUpdates"`
	// AbilitiesOff are switched off for every key that has no exception.
	AbilitiesOff []ability.Ability `json:"abilitiesOff,omitempty"`
}

// Store keeps the settings in a file. It is safe for concurrent use.
type Store struct {
	path  string
	mutex sync.Mutex
	saved Settings
}

// Open reads the file. What it doesn't hold comes from the defaults.
func Open(path string, defaults Settings) (*Store, error) {
	store := &Store{path: path, saved: defaults}
	if err := jsonfile.Read(path, &store.saved); err != nil {
		return nil, err
	}
	store.saved.AbilitiesOff = ability.Known(store.saved.AbilitiesOff)
	return store, nil
}

// Current returns the settings in use.
func (store *Store) Current() Settings {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return store.saved
}

// Save checks and keeps new settings, and returns them tidied.
func (store *Store) Save(wanted Settings) (Settings, error) {
	address, err := cleanAddress(wanted.PublicAddress)
	if err != nil {
		return Settings{}, err
	}
	wanted.PublicAddress = address
	if wanted.MaxListeners < 1 || wanted.MaxListeners > maxListenersLimit {
		return Settings{}, ErrListeners
	}
	if wanted.CacheMegabytes < minCacheMegabytes || wanted.CacheMegabytes > maxCacheMegabytes {
		return Settings{}, ErrCache
	}
	if err := ability.Check(wanted.AbilitiesOff); err != nil {
		return Settings{}, err
	}

	store.mutex.Lock()
	defer store.mutex.Unlock()
	if err := jsonfile.Write(store.path, wanted); err != nil {
		return Settings{}, err
	}
	store.saved = wanted
	return wanted, nil
}

func cleanAddress(address string) (string, error) {
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", ErrAddress
	}
	if parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", ErrAddress
	}
	return address, nil
}
