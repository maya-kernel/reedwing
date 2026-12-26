package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/settings"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	key     = "a-key-for-testing"
	knownID = "yt-abcdefghijk"
)

var songBytes = append([]byte("\x00\x00\x00\x18ftypmp42"), bytes.Repeat([]byte("0123456789"), 1000)...)

type fakeFinder struct{}

func (fakeFinder) Find(context.Context, song.Query, song.Places) ([]song.Candidate, error) {
	return []song.Candidate{{ID: knownID, Title: "Song", Artist: "Singer", DurationMs: 1000, Source: "youtube"}}, nil
}

type fakeSource struct{ err error }

func (source fakeSource) OpenAudio(context.Context, string) (io.ReadCloser, int64, error) {
	if source.err != nil {
		return nil, 0, source.err
	}
	return io.NopCloser(bytes.NewReader(songBytes)), int64(len(songBytes)), nil
}

func openSettings(t *testing.T) *settings.Store {
	t.Helper()
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"), settings.Settings{
		PublicAddress: "http://127.0.0.1:26800", MaxListeners: 5, CacheMegabytes: 2048,
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func newHandler(t *testing.T, source fakeSource) http.Handler {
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
	mux := http.NewServeMux()
	AddRoutes(mux, Options{
		Version:   "test",
		Links:     store,
		Listeners: listeners.New(5),
		Settings:  openSettings(t),
		Finder:    fakeFinder{},
		Library:   library,
	})
	return mux
}

func send(handler http.Handler, method, address, body string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, address, strings.NewReader(body))
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestEveryPrivateCallNeedsTheKey(t *testing.T) {
	handler := newHandler(t, fakeSource{})
	calls := map[string]string{
		"/v1/match":              http.MethodPost,
		"/v1/prepare/" + knownID: http.MethodPost,
		"/v1/stream/" + knownID:  http.MethodGet,
		"/links/mine":            http.MethodGet,
	}
	for address, method := range calls {
		for _, authorization := range []string{"", "Bearer ", "Bearer wrong", key} {
			reply := send(handler, method, address, "{}", map[string]string{"Authorization": authorization})
			if reply.Code != http.StatusUnauthorized {
				t.Errorf("%s with %q answered %d", address, authorization, reply.Code)
			}
		}
	}
}

func TestManifestIsOpen(t *testing.T) {
	reply := send(newHandler(t, fakeSource{}), http.MethodGet, "/manifest", "", nil)
	if reply.Code != http.StatusOK || !strings.Contains(reply.Body.String(), `"contract":1`) {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}
}

func TestMatch(t *testing.T) {
	handler := newHandler(t, fakeSource{})
	cases := map[string]struct {
		body string
		want int
	}{
		"a song":    {`{"title":"Song","artists":["Singer"]}`, http.StatusOK},
		"no title":  {`{"artists":["Singer"]}`, http.StatusBadRequest},
		"not JSON":  {`title=Song`, http.StatusBadRequest},
		"too large": {`{"title":"` + strings.Repeat("a", reply.MaxRequestBytes) + `"}`, http.StatusBadRequest},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			reply := send(handler, http.MethodPost, "/v1/match", test.body, map[string]string{"Authorization": "Bearer " + key})
			if reply.Code != test.want {
				t.Fatalf("answered %d %s", reply.Code, reply.Body)
			}
		})
	}
}

func TestStreamSendsTheRequestedPart(t *testing.T) {
	address := "/v1/stream/" + knownID + "?access_token=" + key
	reply := send(newHandler(t, fakeSource{}), http.MethodGet, address, "", map[string]string{"Range": "bytes=100-109"})

	if reply.Code != http.StatusPartialContent || !bytes.Equal(reply.Body.Bytes(), songBytes[100:110]) {
		t.Fatalf("answered %d with %q", reply.Code, reply.Body)
	}
	if contentType := reply.Header().Get("Content-Type"); contentType != "audio/mp4" {
		t.Fatalf("called it %q", contentType)
	}
}

func TestStreamRefusesOtherIDs(t *testing.T) {
	handler := newHandler(t, fakeSource{})
	for _, id := range []string{"abcdefghijk", "yt-short", "yt-abcdefghij%2F", "yt-http:%2F%2Fa.b"} {
		reply := send(handler, http.MethodGet, "/v1/stream/"+id, "", map[string]string{"Authorization": "Bearer " + key})
		if reply.Code != http.StatusNotFound {
			t.Errorf("%s answered %d", id, reply.Code)
		}
	}
}

func TestStreamHidesWhyItFailed(t *testing.T) {
	handler := newHandler(t, fakeSource{err: errors.New("internal detail")})
	reply := send(handler, http.MethodGet, "/v1/stream/"+knownID, "", map[string]string{"Authorization": "Bearer " + key})
	if reply.Code != http.StatusBadGateway || strings.Contains(reply.Body.String(), "internal detail") {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}
}
