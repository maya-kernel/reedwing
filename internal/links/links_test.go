package links

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/song"
)

const firstKey = "the-first-key-of-all"

func open(t *testing.T, path, key string) *Store {
	t.Helper()
	store, err := Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "links.json")
	return open(t, path, firstKey), path
}

func createLink(t *testing.T, store *Store) (string, Link) {
	t.Helper()
	link, key, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}
	if found, err := store.Find(key); err != nil || !reflect.DeepEqual(found, link) {
		t.Fatalf("found %+v, %v", found, err)
	}
	return key, link
}

func TestUpdate(t *testing.T) {
	store, _ := newStore(t)
	key, link := createLink(t, store)
	choices := song.Choices{Sound: song.SmallSound, Places: song.MusicOnly}
	if err := store.Update(link.ID, "  Laptop ", choices); err != nil {
		t.Fatal(err)
	}

	cases := map[string]struct {
		name    string
		choices song.Choices
		want    error
	}{
		"no name":          {"  ", choices, ErrName},
		"a long name":      {strings.Repeat("é", maxNameLength+1), choices, ErrName},
		"an unknown sound": {"Phone", song.Choices{Sound: "loud", Places: song.MusicOnly}, song.ErrChoice},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if err := store.Update(link.ID, test.name, test.choices); !errors.Is(err, test.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
	if found, err := store.Find(key); err != nil || found.Name != "Laptop" || !reflect.DeepEqual(found.Choices, choices) {
		t.Fatalf("found %+v, %v", found, err)
	}
}

func TestThereIsRoomForSoManyLinks(t *testing.T) {
	store, _ := newStore(t)
	store.saved.Links = make([]Link, maxLinks)
	if _, _, err := store.Create(); !errors.Is(err, ErrFull) {
		t.Fatalf("got %v", err)
	}
}

func TestSwitchedOffAndRemovedLinksAreNotFound(t *testing.T) {
	store, _ := newStore(t)
	key, link := createLink(t, store)
	otherKey, _ := createLink(t, store)

	if err := store.SwitchOn(link.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Find(key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("switched off, got %v", err)
	}
	if err := store.SwitchOn(link.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Find(key); err != nil {
		t.Fatalf("switched on again, got %v", err)
	}

	if err := store.Remove(link.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Find(key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed, got %v", err)
	}
	if err := store.Remove(link.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed twice, got %v", err)
	}
	if _, err := store.Find(otherKey); err != nil {
		t.Fatalf("the other link gave %v", err)
	}
}

func TestLinksSurviveARestartWithoutTheirKeys(t *testing.T) {
	store, path := newStore(t)
	key, link := createLink(t, store)
	if err := store.MarkUsed(link); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), key) || strings.Contains(string(content), firstKey) {
		t.Fatal("the file holds a key")
	}
	found, err := open(t, path, firstKey).Find(key)
	if err != nil || found.KeyStart != key[:keyStartLength] || found.LastUsed != time.Now().UTC().Format(dayFormat) {
		t.Fatalf("found %+v, %v", found, err)
	}
}

func TestARemovedAbilityIsForgotten(t *testing.T) {
	store, path := newStore(t)
	link := store.All()[0]
	if err := store.SetExceptions(link.ID, ability.Exceptions{ability.Radio: true}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	older := strings.Replace(string(content), `"radio": true`, `"radio": true, "teleport": false`, 1)
	if err := os.WriteFile(path, []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}

	store = open(t, path, firstKey)
	exceptions := store.All()[0].Exceptions
	if !maps.Equal(exceptions, ability.Exceptions{ability.Radio: true}) {
		t.Errorf("exceptions: %v", exceptions)
	}
	if err := store.SetExceptions(link.ID, exceptions); err != nil {
		t.Errorf("can't save any more: %v", err)
	}
}

func TestTheFirstKeyGetsALink(t *testing.T) {
	store, path := newStore(t)
	first, err := store.Find(firstKey)
	if err != nil {
		t.Fatal(err)
	}

	const newKey = "a-new-first-key-for-it"
	store = open(t, path, newKey)
	if _, err := store.Find(firstKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the old key gave %v", err)
	}
	replaced, err := store.Find(newKey)
	if err != nil || replaced.ID == first.ID || len(store.All()) != 1 {
		t.Fatalf("found %+v among %d, %v", replaced, len(store.All()), err)
	}

	if err := store.Remove(replaced.ID); err != nil {
		t.Fatal(err)
	}
	if links := open(t, path, newKey).All(); len(links) != 0 {
		t.Fatal("the removed link came back after a restart")
	}
}
