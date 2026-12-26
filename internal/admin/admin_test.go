package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/checkup"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/settings"
	"github.com/maya-kernel/reedwing/internal/ytdlp"
)

const (
	adminKey = "an-admin-key-for-testing"
	linkKey  = "a-link-key-for-testing"
)

type fakeCheckup struct{}

func (fakeCheckup) Parts(context.Context) checkup.Parts {
	return checkup.Parts{Lavalink: true, Cipher: true}
}

func (fakeCheckup) PlayTestSong(context.Context) checkup.TestResult {
	return checkup.TestResult{Quick: true}
}

type fakeUpdater struct{ starts int }

func (*fakeUpdater) State() ytdlp.UpdateState { return ytdlp.UpdateState{Version: "2026.12.12"} }
func (updater *fakeUpdater) Start()           { updater.starts++ }

type silentSource struct{}

func (silentSource) OpenAudio(context.Context, string) (io.ReadCloser, int64, error) {
	return io.NopCloser(bytes.NewReader(nil)), 0, nil
}

type fixture struct {
	options Options
	handler http.Handler
	updater *fakeUpdater
	cookie  *http.Cookie
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	folder := t.TempDir()
	library, err := audio.Open(audio.Options{
		Folder: filepath.Join(folder, "audio"), MaxBytes: 1 << 30,
		Quick: silentSource{}, Better: silentSource{}, Small: silentSource{},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(library.Close)
	linkStore, err := links.Open(filepath.Join(folder, "links.json"), linkKey)
	if err != nil {
		t.Fatal(err)
	}
	settingStore, err := settings.Open(filepath.Join(folder, "settings.json"), settings.Settings{
		PublicAddress: "http://127.0.0.1:4680", MaxListeners: 5, CacheMegabytes: 2048,
	})
	if err != nil {
		t.Fatal(err)
	}

	updater := &fakeUpdater{}
	options := Options{
		Key: adminKey, Links: linkStore, Listeners: listeners.New(5), Library: library,
		Settings: settingStore, Checkup: fakeCheckup{}, Updater: updater,
	}
	return &fixture{options: options, handler: New(options), updater: updater}
}

func (fixture *fixture) send(method, address, body string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, address, strings.NewReader(body))
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	if fixture.cookie != nil {
		request.AddCookie(fixture.cookie)
	}
	recorder := httptest.NewRecorder()
	fixture.handler.ServeHTTP(recorder, request)
	return recorder
}

func (fixture *fixture) signIn(t *testing.T) {
	t.Helper()
	reply := fixture.send(http.MethodPost, "/session", `{"key":"`+adminKey+`"}`, nil)
	cookies := reply.Result().Cookies()
	if reply.Code != http.StatusNoContent || len(cookies) != 1 {
		t.Fatalf("answered %d with %d cookies", reply.Code, len(cookies))
	}
	fixture.cookie = cookies[0]
}

func TestEveryCallNeedsASession(t *testing.T) {
	calls := map[string]string{
		"/state":           http.MethodGet,
		"/links/any":       http.MethodDelete,
		"/invites":         http.MethodPost,
		"/invites/any":     http.MethodDelete,
		"/settings":        http.MethodPut,
		"/test-song":       http.MethodPost,
		"/update":          http.MethodPost,
		"/links/any?again": http.MethodPatch,
	}
	for name, cookie := range map[string]*http.Cookie{
		"no cookie": nil, "a made-up cookie": {Name: cookieName, Value: "guess"}, "an empty one": {Name: cookieName},
	} {
		fixture := newFixture(t)
		fixture.cookie = cookie
		for address, method := range calls {
			if reply := fixture.send(method, address, "{}", nil); reply.Code != http.StatusUnauthorized {
				t.Errorf("%s with %s answered %d", address, name, reply.Code)
			}
		}
	}
}

func TestSignInAndOut(t *testing.T) {
	fixture := newFixture(t)
	for _, wrong := range []string{"", "wrong", linkKey} {
		reply := fixture.send(http.MethodPost, "/session", `{"key":"`+wrong+`"}`, nil)
		if reply.Code != http.StatusForbidden || len(reply.Result().Cookies()) != 0 {
			t.Fatalf("%q answered %d", wrong, reply.Code)
		}
	}

	fixture.signIn(t)
	if !fixture.cookie.HttpOnly || fixture.cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("the cookie is too open: %v", fixture.cookie)
	}
	if reply := fixture.send(http.MethodGet, "/state", "", nil); reply.Code != http.StatusOK {
		t.Fatalf("signed in, answered %d", reply.Code)
	}
	fixture.send(http.MethodDelete, "/session", "", nil)
	if reply := fixture.send(http.MethodGet, "/state", "", nil); reply.Code != http.StatusUnauthorized {
		t.Fatalf("signed out, answered %d", reply.Code)
	}
}

func TestGuessingTheKeyIsSlowedDown(t *testing.T) {
	fixture := newFixture(t)
	for range maxWrongKeys {
		fixture.send(http.MethodPost, "/session", `{"key":"wrong"}`, nil)
	}
	reply := fixture.send(http.MethodPost, "/session", `{"key":"`+adminKey+`"}`, nil)
	if reply.Code != http.StatusTooManyRequests {
		t.Fatalf("answered %d", reply.Code)
	}
}

func TestOtherWebsitesCannotChangeAnything(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	for _, headers := range []map[string]string{
		{"Sec-Fetch-Site": "cross-site"},
		{"Sec-Fetch-Site": "same-site"},
		{"Origin": "https://example.org"},
	} {
		if reply := fixture.send(http.MethodPost, "/update", "", headers); reply.Code != http.StatusForbidden {
			t.Errorf("%v answered %d", headers, reply.Code)
		}
	}
	if fixture.updater.starts != 0 {
		t.Fatal("another website started an update")
	}
}

func TestStateHoldsNoKeys(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	reply := fixture.send(http.MethodGet, "/state", "", nil).Body.String()
	if strings.Contains(strings.ToLower(reply), "hash") || strings.Contains(reply, linkKey) {
		t.Fatalf("answered %s", reply)
	}
	if !strings.Contains(reply, `"name":"First link"`) || !strings.Contains(reply, `"invites":[]`) {
		t.Fatalf("answered %s", reply)
	}
}

func TestSwitchingOffAndRemovingALink(t *testing.T) {
	for name, stop := range map[string]func(*fixture, string) *httptest.ResponseRecorder{
		"switch off": func(fixture *fixture, id string) *httptest.ResponseRecorder {
			return fixture.send(http.MethodPatch, "/links/"+id, `{"isOn":false}`, nil)
		},
		"remove": func(fixture *fixture, id string) *httptest.ResponseRecorder {
			return fixture.send(http.MethodDelete, "/links/"+id, "", nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.signIn(t)
			link, err := fixture.options.Links.Find(linkKey)
			if err != nil {
				t.Fatal(err)
			}
			playing, done, _ := fixture.options.Listeners.Start(t.Context(), link.ID)
			defer done()

			if reply := stop(fixture, link.ID); reply.Code != http.StatusNoContent {
				t.Fatalf("answered %d %s", reply.Code, reply.Body)
			}
			if _, err := fixture.options.Links.Find(linkKey); err == nil {
				t.Fatal("the link still works")
			}
			if playing.Err() == nil {
				t.Fatal("the song went on")
			}
		})
	}
}

func TestInvites(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	var invite links.Invite
	reply := fixture.send(http.MethodPost, "/invites", "", nil)
	if err := json.Unmarshal(reply.Body.Bytes(), &invite); err != nil || reply.Code != http.StatusCreated {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}

	if reply := fixture.send(http.MethodDelete, "/invites/"+invite.Code, "", nil); reply.Code != http.StatusNoContent {
		t.Fatalf("answered %d", reply.Code)
	}
	if reply := fixture.send(http.MethodDelete, "/invites/"+invite.Code, "", nil); reply.Code != http.StatusNotFound {
		t.Fatalf("answered %d the second time", reply.Code)
	}
}

func TestSettingsApplyAtOnce(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	body := `{"publicAddress":"https://music.example.com/","maxListeners":1,"cacheMegabytes":500}`
	reply := fixture.send(http.MethodPut, "/settings", body, nil)
	if reply.Code != http.StatusOK || !strings.Contains(reply.Body.String(), `"https://music.example.com"`) {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}

	_, done, _ := fixture.options.Listeners.Start(t.Context(), "one")
	defer done()
	if _, _, isAllowed := fixture.options.Listeners.Start(t.Context(), "two"); isAllowed {
		t.Fatal("the new limit isn't used")
	}
	if reply := fixture.send(http.MethodPut, "/settings", `{"maxListeners":0}`, nil); reply.Code != http.StatusBadRequest {
		t.Fatalf("no listeners answered %d", reply.Code)
	}
}
