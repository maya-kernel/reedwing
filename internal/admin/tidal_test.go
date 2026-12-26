package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/maya-kernel/reedwing/internal/song"
)

func stateOf(t *testing.T, fixture *fixture) string {
	t.Helper()
	answer := fixture.send(http.MethodGet, "/admin/state", "", nil)
	if answer.Code != http.StatusOK {
		t.Fatalf("the state answered %d", answer.Code)
	}
	return answer.Body.String()
}

func TestSigningInToTidal(t *testing.T) {
	keeperState := `{"isSignedIn":false,"country":"","signInAddress":"https://link.tidal.com/ABCDE"}`
	keeper := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(writer, keeperState)
	}))
	defer keeper.Close()
	fixture := newFixtureWith(t, keeper.URL)
	fixture.signIn(t)

	if answer := fixture.send(http.MethodPost, "/admin/tidal", "", nil); answer.Code != http.StatusNoContent {
		t.Fatalf("answered %d", answer.Code)
	}
	if state := stateOf(t, fixture); !strings.Contains(state, `"signInAddress":"https://link.tidal.com/ABCDE"`) {
		t.Errorf("the page doesn't get the address: %s", state)
	}

	keeperState = `{"isSignedIn":false,"country":"","signInAddress":""}`
	if answer := fixture.send(http.MethodDelete, "/admin/tidal", "", nil); answer.Code != http.StatusNoContent {
		t.Fatalf("answered %d", answer.Code)
	}
	if state := stateOf(t, fixture); strings.Contains(state, "link.tidal.com") {
		t.Errorf("the address is still there: %s", state)
	}
}

func TestTidalWithoutItsContainer(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	if answer := fixture.send(http.MethodPost, "/admin/tidal", "", nil); answer.Code != http.StatusBadGateway {
		t.Errorf("answered %d", answer.Code)
	}
}

func TestLosslessIsForKeysTheHostAllows(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	link := fixture.options.Links.All()[0]
	if link.Sound() != song.BestSound {
		t.Fatalf("a key starts with %s", link.Sound())
	}

	if answer := fixture.send(http.MethodPatch, "/admin/links/"+link.ID, `{"hasLossless":true}`, nil); answer.Code != http.StatusNoContent {
		t.Fatalf("answered %d", answer.Code)
	}
	if allowed := fixture.options.Links.All()[0]; allowed.Sound() != song.LosslessSound {
		t.Errorf("an allowed key gets %s", allowed.Sound())
	}
	var state struct {
		Links []struct {
			HasLossless bool `json:"hasLossless"`
		} `json:"links"`
	}
	if err := json.Unmarshal([]byte(stateOf(t, fixture)), &state); err != nil || !state.Links[0].HasLossless {
		t.Errorf("the page doesn't know: %+v, %v", state, err)
	}

	// Someone who wants small files doesn't get the largest ones.
	small := link.Choices
	small.Sound = song.SmallSound
	if err := fixture.options.Links.Update(link.ID, link.Name, small); err != nil {
		t.Fatal(err)
	}
	if saving := fixture.options.Links.All()[0]; saving.Sound() != song.SmallSound {
		t.Errorf("a key that saves data gets %s", saving.Sound())
	}
}
