package tidal

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

// fakeTidal is hifi-api and the keeper in one.
type fakeTidal struct {
	*httptest.Server
	questions atomic.Int32

	state    map[string]any
	status   int
	quality  string
	manifest string
	tracks   []track
}

func newFakeTidal(t *testing.T) *fakeTidal {
	t.Helper()
	tidal := &fakeTidal{
		state: map[string]any{"isSignedIn": true, "country": "IN", "signInAddress": ""}, status: http.StatusOK,
		quality: losslessQuality, manifest: goodManifest, tracks: []track{offer(5, "Blue Sky", "", 200, "The Example")},
	}
	tidal.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var answer any
		switch request.URL.Path {
		case "/state", "/sign-in":
			answer = tidal.state
		case "/search/":
			tidal.questions.Add(1)
			answer = map[string]any{"data": map[string]any{"items": tidal.tracks}}
		case "/track/":
			tidal.questions.Add(1)
			if tidal.status != http.StatusOK {
				http.Error(writer, "{}", tidal.status)
				return
			}
			answer = map[string]any{"data": map[string]any{
				"assetPresentation": wholeSong, "audioQuality": tidal.quality, "manifestMimeType": manifestKind,
				"manifest": base64.StdEncoding.EncodeToString([]byte(tidal.manifest)),
			}}
		}
		_ = json.NewEncoder(writer).Encode(answer)
	}))
	t.Cleanup(tidal.Close)
	return tidal
}

// fakePieces has the pieces in goodManifest.
type fakePieces struct{}

func (fakePieces) RoundTrip(request *http.Request) (*http.Response, error) {
	content := fragmentOf("sound", 40)
	if request.URL.Path == "/start" {
		content = startOfSong("fLaC")
	}
	answer := httptest.NewRecorder()
	http.ServeContent(answer, request, "", time.Time{}, bytes.NewReader(content))
	return answer.Result(), nil
}

type fakeSongs map[string]music.Song

func (songs fakeSongs) Song(_ context.Context, videoID string) (music.Song, error) {
	song, isThere := songs[videoID]
	if !isThere {
		return music.Song{}, ytmusic.ErrNotFound
	}
	return song, nil
}

func openSource(t *testing.T, tidal *fakeTidal) (*Source, *Account) {
	t.Helper()
	account := NewAccount(tidal.URL)
	account.look(t.Context())
	return NewSource(account, tidal.URL, fakeSongs{
		"known":   {Title: "Blue Sky", Artists: []string{"The Example"}, DurationMs: 200_000},
		"another": {Title: "Red Sky", Artists: []string{"The Example"}, DurationMs: 200_000},
		"video":   {Title: "Blue Sky", Artists: []string{"The Example"}, DurationMs: 200_000, IsVideo: true},
	}), account
}

func TestASongTidalDoesNotHaveIsAskedForOnce(t *testing.T) {
	tidal := newFakeTidal(t)
	source, _ := openSource(t, tidal)
	for range 3 {
		if _, _, err := source.OpenAudio(t.Context(), "another"); !errors.Is(err, audio.ErrNotThere) {
			t.Fatalf("got %v", err)
		}
	}
	if asked := tidal.questions.Load(); asked != 1 {
		t.Errorf("Tidal was asked %d times", asked)
	}
}

func TestSongsAreFetchedOneAtATime(t *testing.T) {
	source, _ := openSource(t, newFakeTidal(t))
	source.pieces = &http.Client{Transport: fakePieces{}}
	first, _, err := source.OpenAudio(t.Context(), "known")
	if err != nil {
		t.Fatal(err)
	}

	// What Tidal doesn't have needs no turn.
	if _, _, err := source.OpenAudio(t.Context(), "another"); !errors.Is(err, audio.ErrNotThere) {
		t.Errorf("got %v", err)
	}
	impatient, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := source.OpenAudio(impatient, "video"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a second song at the same time: got %v", err)
	}

	first.Close()
	second, _, err := source.OpenAudio(t.Context(), "video")
	if err != nil {
		t.Fatal(err)
	}
	second.Close()
}

func TestAVideoIsLookedUpAgainOnceItIsKnown(t *testing.T) {
	source, _ := openSource(t, newFakeTidal(t))
	if source.PlaysSongOf(t.Context(), "unknown") {
		t.Error("nobody knows this video")
	}
	source.songs.(fakeSongs)["unknown"] = source.songs.(fakeSongs)["video"]
	if !source.PlaysSongOf(t.Context(), "unknown") {
		t.Error("the video isn't looked up any more")
	}
}

func TestTidalIsNotAskedWithoutNeed(t *testing.T) {
	tidal := newFakeTidal(t)
	source, account := openSource(t, tidal)
	if _, _, err := source.OpenAudio(t.Context(), "unknown"); !errors.Is(err, audio.ErrNotThere) {
		t.Errorf("unknown: got %v", err)
	}
	tidal.state = map[string]any{"isSignedIn": false}
	account.look(t.Context())
	if _, _, err := source.OpenAudio(t.Context(), "known"); !errors.Is(err, audio.ErrNotThere) {
		t.Errorf("signed out: got %v", err)
	}
	if asked := tidal.questions.Load(); asked != 0 {
		t.Errorf("Tidal was asked %d times", asked)
	}
}

func TestOnlyVideosPlayAsAnotherSong(t *testing.T) {
	source, account := openSource(t, newFakeTidal(t))
	for videoID, want := range map[string]bool{"video": true, "known": false, "another": false, "unknown": false} {
		if got := source.PlaysSongOf(t.Context(), videoID); got != want {
			t.Errorf("%s: got %v", videoID, got)
		}
	}
	account.change(AccountState{})
	if source.PlaysSongOf(t.Context(), "video") {
		t.Error("a video plays as its song while nobody is signed in")
	}
}

func TestARefusedAccountIsLeftAlone(t *testing.T) {
	for name, refuse := range map[string]func(*fakeTidal){
		"blocked":     func(tidal *fakeTidal) { tidal.status = http.StatusUnauthorized },
		"no lossless": func(tidal *fakeTidal) { tidal.quality = "HIGH" },
	} {
		t.Run(name, func(t *testing.T) {
			tidal := newFakeTidal(t)
			refuse(tidal)
			source, account := openSource(t, tidal)
			for range 10 {
				if _, _, err := source.OpenAudio(t.Context(), "known"); err == nil {
					t.Fatal("the song was opened")
				}
			}
			// One search, and as many tries as it takes to be sure.
			if asked := tidal.questions.Load(); asked != 1+maxRefusalsInARow {
				t.Errorf("Tidal was asked %d times", asked)
			}
			account.look(t.Context())
			if state := account.State(); !state.IsRefused || !state.IsSignedIn {
				t.Errorf("got %+v", state)
			}
		})
	}
}

func TestABusyTidalIsLeftAloneToo(t *testing.T) {
	tidal := newFakeTidal(t)
	tidal.status = http.StatusTooManyRequests
	source, account := openSource(t, tidal)
	for range 5 {
		_, _, _ = source.OpenAudio(t.Context(), "known")
	}
	if asked := tidal.questions.Load(); asked != 2 || account.State().IsRefused {
		t.Errorf("Tidal was asked %d times, %+v", asked, account.State())
	}
}

func TestSigningIn(t *testing.T) {
	tidal := newFakeTidal(t)
	tidal.state = map[string]any{"isSignedIn": false, "signInAddress": "https://link.tidal.com/ABCDE"}
	account := NewAccount(tidal.URL)
	if err := account.SignIn(t.Context()); err != nil {
		t.Fatal(err)
	}
	if state := account.State(); state.SignInAddress != "https://link.tidal.com/ABCDE" || !state.IsPossible {
		t.Errorf("got %+v", state)
	}

	// The page makes a link of the address, so no other one gets through.
	tidal.state = map[string]any{"isSignedIn": false, "signInAddress": "javascript:alert(1)"}
	if err := account.SignIn(t.Context()); !errors.Is(err, ErrNoAddress) || account.State().SignInAddress != "" {
		t.Errorf("got %v, %+v", err, account.State())
	}
}

func TestWithoutTheContainer(t *testing.T) {
	tidal := newFakeTidal(t)
	source, account := openSource(t, tidal)
	tidal.Close()
	account.look(t.Context())
	if state := account.State(); state != (AccountState{}) {
		t.Errorf("got %+v", state)
	}
	if _, _, err := source.OpenAudio(t.Context(), "known"); !errors.Is(err, audio.ErrNotThere) {
		t.Errorf("got %v", err)
	}
	if err := account.SignIn(t.Context()); err == nil || strings.Contains(err.Error(), "token") {
		t.Errorf("got %v", err)
	}
}

func TestErrorsHideWhatSomeoneListensTo(t *testing.T) {
	tidal := newFakeTidal(t)
	source, _ := openSource(t, tidal)
	tidal.Close()
	if _, _, err := source.OpenAudio(t.Context(), "known"); err == nil || strings.Contains(err.Error(), "Sky") {
		t.Errorf("got %v", err)
	}
}
