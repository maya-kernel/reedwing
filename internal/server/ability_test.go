package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/maya-kernel/reedwing/internal/ability"
)

func capabilities(t *testing.T, fixture *fixture, address string, headers map[string]string) []string {
	t.Helper()
	var manifest struct {
		Capabilities []string `json:"capabilities"`
	}
	answer := send(fixture.handler, http.MethodGet, address, "", headers)
	if err := json.Unmarshal(answer.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest.Capabilities
}

func TestSwitchedOffAbilitiesAreGone(t *testing.T) {
	fixture := newFixture(t, fakeSource{}, 5)
	link, err := fixture.store.Find(key)
	if err != nil {
		t.Fatal(err)
	}

	// The host switches two off for everyone and one of them on again for this key. The
	// listener switches off a third.
	general := fixture.settings.Current()
	general.AbilitiesOff = []ability.Ability{ability.Radio, ability.Moods}
	if _, err := fixture.settings.Save(general); err != nil {
		t.Fatal(err)
	}
	if err := fixture.store.SetExceptions(link.ID, ability.Exceptions{ability.Moods: true}); err != nil {
		t.Fatal(err)
	}
	details := `{"name":"Laptop","choices":{"sound":"best","places":"all","abilitiesOff":["lyrics"]}}`
	if answer := send(fixture.handler, http.MethodPut, "/links/mine", details, bearer(key)); answer.Code != http.StatusNoContent {
		t.Fatalf("answered %d", answer.Code)
	}

	withoutKey := capabilities(t, fixture, "/manifest", nil)
	if slices.Contains(withoutKey, "moods") || !slices.Contains(withoutKey, "lyrics") {
		t.Errorf("without a key: %v", withoutKey)
	}
	for name, mine := range map[string][]string{
		"with the key": capabilities(t, fixture, "/manifest", bearer(key)),
		"by the link":  capabilities(t, fixture, "/"+key+"/manifest.json", nil),
	} {
		if !slices.Contains(mine, "moods") || !slices.Contains(mine, "stream") ||
			slices.Contains(mine, "radio") || slices.Contains(mine, "lyrics") {
			t.Errorf("%s: %v", name, mine)
		}
	}

	for address, isOff := range map[string]bool{"/v1/radio": true, "/v1/lyrics": true, "/v1/import": false} {
		answer := send(fixture.handler, http.MethodPost, address, `{}`, bearer(key))
		if (answer.Code == http.StatusForbidden) != isOff {
			t.Errorf("%s answered %d", address, answer.Code)
		}
		if isOff && !strings.Contains(answer.Body.String(), "switched_off") {
			t.Errorf("%s doesn't say why: %s", address, answer.Body)
		}
	}
}

func TestAnyCallCountsAsUsingTheKey(t *testing.T) {
	fixture := newFixture(t, fakeSource{}, 5)
	if answer := send(fixture.handler, http.MethodGet, "/v1/skips/not-a-song", "", bearer(key)); answer.Code != http.StatusNotFound {
		t.Fatalf("answered %d", answer.Code)
	}
	if link, err := fixture.store.Find(key); err != nil || link.LastUsed == "" {
		t.Errorf("last used %q, error %v", link.LastUsed, err)
	}
}

type everyVideoIsASong struct{}

func (everyVideoIsASong) PlaysSongOf(context.Context, string) bool { return true }

func TestALosslessSongHasNothingToSkip(t *testing.T) {
	// There is nobody to ask for what is marked in the video, so asking would fail.
	fixture := newFixture(t, fakeSource{}, 5)
	link, err := fixture.store.Find(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.store.AllowLossless(link.ID, true); err != nil {
		t.Fatal(err)
	}
	answer := send(fixture.handler, http.MethodGet, "/v1/skips/yt-aaaaaaaaaaa", "", bearer(key))
	if answer.Code != http.StatusOK || !strings.Contains(answer.Body.String(), `"skips":[]`) {
		t.Errorf("answered %d %s", answer.Code, answer.Body)
	}
}

func TestBadQuestionsAreExplained(t *testing.T) {
	fixture := newFixture(t, fakeSource{}, 5)
	for address, want := range map[string]int{
		"/v1/search":                    http.StatusBadRequest,
		"/v1/search?q=a&kind=teleport":  http.StatusBadRequest,
		"/v1/artists/not-an-artist":     http.StatusNotFound,
		"/v1/albums/not-an-album":       http.StatusNotFound,
		"/v1/playlists/..":              http.StatusTemporaryRedirect,
		"/v1/moods/%2e%2e%2fbrowse":     http.StatusNotFound,
		"/v1/podcasts/not-a-podcast":    http.StatusNotFound,
		"/v1/skips/not-a-song":          http.StatusNotFound,
		"/v1/download/not-a-song":       http.StatusNotFound,
		"/v1/stream/st-not-a-station":   http.StatusNotFound,
		"/v1/search?q=nobody+listening": http.StatusBadGateway,
	} {
		if answer := send(fixture.handler, http.MethodGet, address, "", bearer(key)); answer.Code != want {
			t.Errorf("%s answered %d, not %d", address, answer.Code, want)
		}
	}

	answer := send(fixture.handler, http.MethodPost, "/v1/import", `{"url":"https://example.com/list"}`, bearer(key))
	if answer.Code != http.StatusBadRequest || !strings.Contains(answer.Body.String(), "unsupported_link") {
		t.Errorf("answered %d %s", answer.Code, answer.Body)
	}
}
