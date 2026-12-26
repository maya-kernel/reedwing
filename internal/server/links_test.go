package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/catalogue"
	"github.com/maya-kernel/reedwing/internal/covers"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/listed"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/settings"
	"github.com/maya-kernel/reedwing/internal/song"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

// recordingFinder remembers where it was asked to search.
type recordingFinder struct{ places *song.Places }

func (finder recordingFinder) Find(_ context.Context, _ song.Query, places song.Places) ([]song.Candidate, error) {
	*finder.places = places
	return nil, nil
}

type fixture struct {
	handler   http.Handler
	store     *links.Store
	listeners *listeners.Listeners
	settings  *settings.Store
	places    song.Places
}

func newFixture(t *testing.T, source audio.Source, listenerLimit int) *fixture {
	t.Helper()
	library, err := audio.Open(audio.Options{
		Folder:   filepath.Join(t.TempDir(), "audio"),
		MaxBytes: 1 << 30,
		Quick:    source,
		Better:   source,
		Small:    source,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(library.Close)
	store, err := links.Open(filepath.Join(t.TempDir(), "links.json"), key)
	if err != nil {
		t.Fatal(err)
	}

	fixture := &fixture{store: store, listeners: listeners.New(listenerLimit), settings: openSettings(t)}
	mux := http.NewServeMux()
	AddRoutes(mux, Options{
		Version:   "test",
		Links:     store,
		Listeners: fixture.listeners,
		Settings:  fixture.settings,
		Catalogue: newCatalogue(t),
		Finder:    recordingFinder{&fixture.places},
		Library:   library,
		Lossless:  everyVideoIsASong{},
	})
	fixture.handler = mux
	return fixture
}

// newCatalogue asks an address where nothing answers.
func newCatalogue(t *testing.T) *catalogue.Catalogue {
	t.Helper()
	source := ytmusic.At("http://127.0.0.1:1")
	covers, err := covers.Open(source, filepath.Join(t.TempDir(), "covers.json"))
	if err != nil {
		t.Fatal(err)
	}
	songs, err := listed.Open(source, filepath.Join(t.TempDir(), "songs.json"))
	if err != nil {
		t.Fatal(err)
	}
	return catalogue.New(source, covers, songs)
}

// createLink sets up a new key through the public page's own call.
func (fixture *fixture) createLink(t *testing.T, details string) string {
	t.Helper()
	_, key, err := fixture.store.Create()
	if err != nil {
		t.Fatal(err)
	}
	if reply := send(fixture.handler, http.MethodPut, "/links/mine", details, bearer(key)); reply.Code != http.StatusNoContent {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}
	return key
}

func bearer(key string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + key}
}

func TestALinksChoicesAreUsed(t *testing.T) {
	fixture := newFixture(t, fakeSource{}, 5)
	music := fixture.createLink(t, `{"name":"Phone","choices":{"sound":"small","places":"music"}}`)
	everywhere := fixture.createLink(t, `{"name":"Laptop","choices":{"sound":"best","places":"all"}}`)

	for key, want := range map[string]song.Places{music: song.MusicOnly, everywhere: song.MusicAndVideos} {
		reply := send(fixture.handler, http.MethodPost, "/v1/match", `{"title":"Song"}`, bearer(key))
		if reply.Code != http.StatusOK || fixture.places != want {
			t.Fatalf("answered %d and searched %q", reply.Code, fixture.places)
		}
	}

	change := `{"name":"Old phone","choices":{"sound":"best","places":"all"}}`
	if reply := send(fixture.handler, http.MethodPut, "/links/mine", change, bearer(music)); reply.Code != http.StatusNoContent {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}
	reply := send(fixture.handler, http.MethodGet, "/links/mine", "", bearer(music))
	if !strings.HasPrefix(reply.Body.String(), strings.TrimSuffix(change, "}")) {
		t.Fatalf("answered %s", reply.Body)
	}
}

func TestOpeningALink(t *testing.T) {
	fixture := newFixture(t, fakeSource{}, 5)
	cases := map[string]struct {
		key, accept string
		wantStatus  int
		wantType    string
	}{
		"a player":              {key, "*/*", http.StatusOK, "application/json"},
		"a player, wrong key":   {"wrong", "", http.StatusUnauthorized, "application/json"},
		"a browser":             {key, "text/html,application/xhtml+xml", http.StatusOK, "text/html"},
		"a browser, wrong link": {"wrong", "text/html", http.StatusOK, "text/html"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			address := "/" + test.key + "/manifest.json"
			reply := send(fixture.handler, http.MethodGet, address, "", map[string]string{"Accept": test.accept})
			contentType := reply.Header().Get("Content-Type")
			if reply.Code != test.wantStatus || !strings.HasPrefix(contentType, test.wantType) {
				t.Fatalf("answered %d as %s", reply.Code, contentType)
			}
		})
	}
}

func TestOnlyARightKeyCanBeSetUp(t *testing.T) {
	fixture := newFixture(t, fakeSource{}, 5)
	details := `{"name":"Laptop","choices":{"sound":"best","places":"all"}}`
	for _, wrong := range []string{"", "wrong", key[:len(key)-1]} {
		if reply := send(fixture.handler, http.MethodPut, "/links/mine", details, bearer(wrong)); reply.Code != http.StatusUnauthorized {
			t.Errorf("%q answered %d", wrong, reply.Code)
		}
	}
}

func TestTooManyListeners(t *testing.T) {
	fixture := newFixture(t, fakeSource{}, 1)
	second := fixture.createLink(t, `{"name":"Phone","choices":{"sound":"best","places":"all"}}`)

	if reply := send(fixture.handler, http.MethodGet, "/v1/stream/"+knownID, "", bearer(key)); reply.Code != http.StatusOK {
		t.Fatalf("answered the first listener %d", reply.Code)
	}
	reply := send(fixture.handler, http.MethodGet, "/v1/stream/"+knownID, "", bearer(second))
	if reply.Code != http.StatusServiceUnavailable || reply.Header().Get("Retry-After") == "" {
		t.Fatalf("answered the second listener %d", reply.Code)
	}
}

// endlessSource sends the start of a song and then nothing, until it is stopped.
type endlessSource struct{}

func (endlessSource) OpenAudio(ctx context.Context, _ string) (io.ReadCloser, int64, error) {
	reader, writer := io.Pipe()
	go func() {
		writer.Write(songBytes)
		<-ctx.Done()
		writer.CloseWithError(ctx.Err())
	}()
	return reader, int64(len(songBytes) * 2), nil
}

func TestStoppingALinkCutsOffItsSong(t *testing.T) {
	fixture := newFixture(t, endlessSource{}, 5)
	web := httptest.NewServer(fixture.handler)
	t.Cleanup(web.Close)
	link, err := fixture.store.Find(key)
	if err != nil {
		t.Fatal(err)
	}

	response, err := http.Get(web.URL + "/v1/stream/" + knownID + "?access_token=" + key)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if _, err := io.ReadFull(response.Body, make([]byte, len(songBytes))); err != nil {
		t.Fatal(err)
	}

	fixture.listeners.Stop(link.ID)
	ended := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(response.Body)
		ended <- err
	}()
	select {
	case err := <-ended:
		if err == nil {
			t.Fatal("the song ended as if it were whole")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the song went on")
	}
}
