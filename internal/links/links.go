// Package links keeps the links people play through and the invites that make them.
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

	"github.com/maya-kernel/reedwing/internal/jsonfile"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	maxLinks      = 200
	maxNameLength = 40
	firstLinkName = "First link"
	dayFormat     = time.DateOnly
)

var (
	ErrNotFound  = errors.New("there is no such link or invite")
	ErrWrongCode = errors.New("the invite code is wrong, used or too old")
	ErrName      = errors.New("the name must have 1 to 40 characters")
	ErrFull      = errors.New("there are too many links or invites")
)

// Link lets one person play songs. Its key is only known to them: the file holds a
// hash.
type Link struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	KeyHash string       `json:"keyHash"`
	Choices song.Choices `json:"choices"`
	IsOff   bool         `json:"isOff"`
	// LastUsed is a day in UTC, or empty. Nothing finer is kept about people.
	LastUsed string `json:"lastUsed"`
}

type contents struct {
	// FirstKeyHash remembers which first key was taken in, so removing its link lasts.
	FirstKeyHash string   `json:"firstKeyHash"`
	Links        []Link   `json:"links"`
	Invites      []Invite `json:"invites"`
}

// Store keeps links and invites in a file. It is safe for concurrent use.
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

	firstHash := hashKey(firstKey)
	if store.saved.FirstKeyHash == firstHash {
		return store, nil
	}
	return store, store.change(func(edited *contents) error {
		edited.Links = slices.DeleteFunc(edited.Links, func(link Link) bool {
			return link.KeyHash == edited.FirstKeyHash
		})
		edited.FirstKeyHash = firstHash
		edited.Links = append(edited.Links, Link{
			ID:      rand.Text(),
			Name:    firstLinkName,
			KeyHash: firstHash,
			Choices: song.DefaultChoices(),
		})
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

// Create uses up an invite and returns the new link's key, which can't be read again.
func (store *Store) Create(code, name string, choices song.Choices) (string, error) {
	name, err := cleanName(name)
	if err != nil {
		return "", err
	}
	if err := choices.Validate(); err != nil {
		return "", err
	}

	key := rand.Text()
	err = store.change(func(edited *contents) error {
		position := findInvite(edited.Invites, code)
		if position < 0 {
			return ErrWrongCode
		}
		if len(edited.Links) >= maxLinks {
			return ErrFull
		}

		edited.Invites = slices.Delete(edited.Invites, position, position+1)
		edited.Links = append(edited.Links, Link{
			ID:      rand.Text(),
			Name:    name,
			KeyHash: hashKey(key),
			Choices: choices,
		})
		return nil
	})
	return key, err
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
	edited.Invites = withoutExpired(store.saved.Invites)
	if err := edit(&edited); err != nil {
		return err
	}
	if err := jsonfile.Write(store.path, edited); err != nil {
		return err
	}
	store.saved = edited
	return nil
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
