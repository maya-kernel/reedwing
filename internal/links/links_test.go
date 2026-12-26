package links

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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

func newLink(t *testing.T, store *Store, name string) (string, Link) {
	t.Helper()
	invite, err := store.NewInvite()
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.Create(invite.Code, name, song.DefaultChoices())
	if err != nil {
		t.Fatal(err)
	}
	link, err := store.Find(key)
	if err != nil {
		t.Fatal(err)
	}
	return key, link
}

func TestAnInviteMakesOneLink(t *testing.T) {
	store, _ := newStore(t)
	invite, err := store.NewInvite()
	if err != nil {
		t.Fatal(err)
	}

	typed := " " + strings.ToLower(strings.ReplaceAll(invite.Code, "-", " "))
	choices := song.Choices{Sound: song.SmallSound, Places: song.MusicOnly}
	key, err := store.Create(typed, "  Laptop ", choices)
	if err != nil {
		t.Fatal(err)
	}
	if link, err := store.Find(key); err != nil || link.Name != "Laptop" || link.Choices != choices {
		t.Fatalf("found %+v, %v", link, err)
	}
	if _, err := store.Create(invite.Code, "Again", choices); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("the used code gave %v", err)
	}
}

func TestCreateRefuses(t *testing.T) {
	store, _ := newStore(t)
	invite, err := store.NewInvite()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		code, name string
		choices    song.Choices
		want       error
	}{
		"a wrong code":     {"AAAA-AAAA", "Laptop", song.DefaultChoices(), ErrWrongCode},
		"no code":          {"", "Laptop", song.DefaultChoices(), ErrWrongCode},
		"no name":          {invite.Code, "  ", song.DefaultChoices(), ErrName},
		"a long name":      {invite.Code, strings.Repeat("é", maxNameLength+1), song.DefaultChoices(), ErrName},
		"an unknown sound": {invite.Code, "Laptop", song.Choices{Sound: "loud", Places: song.MusicOnly}, song.ErrChoice},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := store.Create(test.code, test.name, test.choices); !errors.Is(err, test.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
	if len(store.Invites()) != 1 {
		t.Fatal("a refused try used up the invite")
	}
}

func TestAnInviteEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, _ := newStore(t)
		invite, err := store.NewInvite()
		if err != nil {
			t.Fatal(err)
		}

		time.Sleep(inviteLifetime)
		if _, err := store.Create(invite.Code, "Laptop", song.DefaultChoices()); !errors.Is(err, ErrWrongCode) {
			t.Fatalf("got %v", err)
		}
		if len(store.Invites()) != 0 {
			t.Fatal("the old invite is still listed")
		}
	})
}

func TestSwitchedOffAndRemovedLinksAreNotFound(t *testing.T) {
	store, _ := newStore(t)
	key, link := newLink(t, store, "Laptop")
	otherKey, _ := newLink(t, store, "Phone")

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
	key, link := newLink(t, store, "Laptop")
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
	if err != nil || found.Name != "Laptop" || found.LastUsed != time.Now().UTC().Format(dayFormat) {
		t.Fatalf("found %+v, %v", found, err)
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
