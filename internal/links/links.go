// Package links keeps the links people play through, each with its own API key.
package links

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/jsonfile"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	maxLinks       = 200
	maxNameLength  = 40
	keyStartLength = 4
	firstLinkName  = "First key"
	newLinkName    = "New key"
	dayFormat      = time.DateOnly
)

var (
	ErrNotFound = errors.New("there is no such link")
	ErrName     = errors.New("the name must have 1 to 40 characters")
	ErrFull     = errors.New("there are too many links")
)

// Link lets one person play songs. The file holds a hash of its key, never the key.
type Link struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// KeyStart is just enough of the key to tell it from others.
	KeyStart string       `json:"keyStart"`
	KeyHash  string       `json:"keyHash"`
	Choices  song.Choices `json:"choices"`
	IsOff    bool         `json:"isOff"`
	// Exceptions are the host's switches for this link alone.
	Exceptions ability.Exceptions `json:"exceptions,omitempty"`
	// HasLossless is off until the host switches it on: it uses the host's own account.
	HasLossless bool `json:"hasLossless,omitempty"`
	// LastUsed is a day in UTC, or empty. Nothing finer is kept about people.
	LastUsed string `json:"lastUsed"`
}

type contents struct {
	// FirstKeyHash remembers which first key was taken in, so removing its link lasts.
	FirstKeyHash string `json:"firstKeyHash"`
	Links        []Link `json:"links"`
}

// Store keeps links in a file. It is safe for concurrent use.
type Store struct {
	path  string
	mutex sync.Mutex
	saved contents
}

// Open reads the file. The first key, made when Reedwing first starts, gets a link of
// its own; a changed first key replaces that link's old one.
func Open(path, firstKey string) (*Store, error) {
	store := &Store{path: path}
	if err := jsonfile.Read(path, &store.saved); err != nil {
		return nil, err
	}
	for position := range store.saved.Links {
		link := &store.saved.Links[position]
		link.Exceptions = link.Exceptions.Known()
	}

	firstHash := hashKey(firstKey)
	if store.saved.FirstKeyHash == firstHash {
		return store, nil
	}
	return store, store.change(func(edited *contents) error {
		edited.Links = slices.DeleteFunc(edited.Links, func(link Link) bool {
			return link.KeyHash == edited.FirstKeyHash
		})
		edited.FirstKeyHash = firstHash
		edited.Links = append(edited.Links, newLink(firstLinkName, firstKey))
		return nil
	})
}

// Find returns the link with this key, unless it is switched off.
func (store *Store) Find(key string) (Link, error) {
	hash := []byte(hashKey(key))
	store.mutex.Lock()
	defer store.mutex.Unlock()

	for _, link := range store.saved.Links {
		if subtle.ConstantTimeCompare(hash, []byte(link.KeyHash)) == 1 && !link.IsOff {
			return link, nil
		}
	}
	return Link{}, ErrNotFound
}

// All returns every link, the oldest first.
func (store *Store) All() []Link {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return slices.Clone(store.saved.Links)
}

// Create makes a link and its key, which can't be read again.
func (store *Store) Create() (Link, string, error) {
	key := rand.Text()
	link := newLink(newLinkName, key)
	err := store.change(func(edited *contents) error {
		if len(edited.Links) >= maxLinks {
			return ErrFull
		}
		edited.Links = append(edited.Links, link)
		return nil
	})
	return link, key, err
}

// Update changes a link's name and choices.
func (store *Store) Update(id, name string, choices song.Choices) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	if err := choices.Validate(); err != nil {
		return err
	}
	return store.changeLink(id, func(link *Link) {
		link.Name = name
		link.Choices = choices
	})
}

// SwitchOn lets a link play again, or stops it without removing it.
func (store *Store) SwitchOn(id string, isOn bool) error {
	return store.changeLink(id, func(link *Link) { link.IsOff = !isOn })
}

// SetExceptions replaces the host's switches for this link alone.
func (store *Store) SetExceptions(id string, exceptions ability.Exceptions) error {
	if err := exceptions.Check(); err != nil {
		return err
	}
	return store.changeLink(id, func(link *Link) { link.Exceptions = exceptions })
}

// AllowLossless lets a link play lossless songs, or stops it.
func (store *Store) AllowLossless(id string, isAllowed bool) error {
	return store.changeLink(id, func(link *Link) { link.HasLossless = isAllowed })
}

// Sound returns what a link's songs sound like.
func (link Link) Sound() song.Sound {
	if link.HasLossless && link.Choices.Sound == song.BestSound {
		return song.LosslessSound
	}
	return link.Choices.Sound
}

// Remove deletes a link for good.
func (store *Store) Remove(id string) error {
	return store.change(func(edited *contents) error {
		position := findLink(edited.Links, id)
		if position < 0 {
			return ErrNotFound
		}
		edited.Links = slices.Delete(edited.Links, position, position+1)
		return nil
	})
}

// MarkUsed notes that a link was used today. It writes at most once a day.
func (store *Store) MarkUsed(link Link) error {
	today := time.Now().UTC().Format(dayFormat)
	if link.LastUsed == today {
		return nil
	}
	return store.changeLink(link.ID, func(link *Link) { link.LastUsed = today })
}

func (store *Store) changeLink(id string, edit func(*Link)) error {
	return store.change(func(edited *contents) error {
		position := findLink(edited.Links, id)
		if position < 0 {
			return ErrNotFound
		}
		edit(&edited.Links[position])
		return nil
	})
}

// change edits a copy and keeps it only once it is saved.
func (store *Store) change(edit func(*contents) error) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	edited := store.saved
	edited.Links = slices.Clone(store.saved.Links)
	if err := edit(&edited); err != nil {
		return err
	}
	if err := jsonfile.Write(store.path, edited); err != nil {
		return err
	}
	store.saved = edited
	return nil
}

func newLink(name, key string) Link {
	start := []rune(key)
	return Link{
		ID:       rand.Text(),
		Name:     name,
		KeyStart: string(start[:min(keyStartLength, len(start))]),
		KeyHash:  hashKey(key),
		Choices:  song.DefaultChoices(),
	}
}

func findLink(links []Link, id string) int {
	return slices.IndexFunc(links, func(link Link) bool { return link.ID == id })
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	hasControl := strings.ContainsFunc(name, unicode.IsControl)
	if name == "" || hasControl || !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxNameLength {
		return "", ErrName
	}
	return name, nil
}

func hashKey(key string) string {
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:])
}
