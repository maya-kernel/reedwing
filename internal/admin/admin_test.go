package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/checkup"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/outside"
	"github.com/maya-kernel/reedwing/internal/settings"
	"github.com/maya-kernel/reedwing/internal/tidal"
	"github.com/maya-kernel/reedwing/internal/updates"
	"github.com/maya-kernel/reedwing/internal/youtube"
)

const (
	linkKey      = "a-link-key-for-testing"
	rightDetails = `{"userName":"Host","password":"a test password"}`
)

type fakeCheckup struct{}

func (fakeCheckup) Parts(context.Context) checkup.Parts {
	return checkup.Parts{Lavalink: true, Cipher: true}
}

func (fakeCheckup) PlayTestSong(context.Context) checkup.TestResult {
	return checkup.TestResult{Quick: true}
}

type fakeUpdates struct{ starts int }

func (*fakeUpdates) State(context.Context) updates.State {
	return updates.State{Parts: []updates.PartState{{Name: "yt-dlp", Version: "2026.12.12"}}}
}
func (fake *fakeUpdates) Start() { fake.starts++ }

type silentSource struct{}

func (silentSource) OpenAudio(context.Context, string) (io.ReadCloser, int64, error) {
	return io.NopCloser(bytes.NewReader(nil)), 0, nil
}

type fixture struct {
	options  Options
	handler  http.Handler
	updates  *fakeUpdates
	lavalink *fakeLavalink
	checker  *fakeChecker
	cookie   *http.Cookie
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureWith(t, "")
}

func newFixtureWith(t *testing.T, tidalURL string) *fixture {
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
		PublicAddress: "http://127.0.0.1:26800", MaxListeners: 5, CacheMegabytes: 2048,
	})
	if err != nil {
		t.Fatal(err)
	}

	account, err := OpenAccount(filepath.Join(folder, "admin.json"))
	if err != nil {
		t.Fatal(err)
	}

	logPath := filepath.Join(folder, "lavalink.log")
	lavalink := &fakeLavalink{logPath: logPath}
	login, err := youtube.OpenLogin(lavalink, filepath.Join(folder, "youtube.json"), logPath)
	if err != nil {
		t.Fatal(err)
	}
	cookies, err := youtube.OpenCookies(filepath.Join(folder, "youtube-cookies.json"))
	if err != nil {
		t.Fatal(err)
	}

	access, err := outside.Open(outside.Options{Path: filepath.Join(folder, "outside.json"), Port: "26800"})
	if err != nil {
		t.Fatal(err)
	}

	fakeUpdates := &fakeUpdates{}
	checker := &fakeChecker{}
	options := Options{
		Account: account, Links: linkStore, Listeners: listeners.New(5), Library: library,
		Settings: settingStore, Checkup: fakeCheckup{}, Updates: fakeUpdates,
		Login: login, Cookies: cookies, Checker: checker, Tidal: tidal.NewAccount(tidalURL),
		Outside: access,
	}
	mux := http.NewServeMux()
	AddRoutes(mux, options)
	return &fixture{options: options, handler: mux, updates: fakeUpdates, lavalink: lavalink, checker: checker}
}

func (fixture *fixture) send(method, address, body string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, address, strings.NewReader(body))
	request.Host = "127.0.0.1:26800"
	if host := headers["Host"]; host != "" {
		request.Host = host
	}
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

// signIn creates the account, which signs in as well.
func (fixture *fixture) signIn(t *testing.T) {
	t.Helper()
	reply := fixture.send(http.MethodPost, "/admin/account", rightDetails, nil)
	cookies := reply.Result().Cookies()
	if reply.Code != http.StatusNoContent || len(cookies) != 1 {
		t.Fatalf("answered %d with %d cookies", reply.Code, len(cookies))
	}
	fixture.cookie = cookies[0]
}

// calls are all that need a session. A query tells two methods of one address apart.
var calls = map[string]string{
	"/admin/state":                  http.MethodGet,
	"/admin/links/any":              http.MethodDelete,
	"/admin/links":                  http.MethodPost,
	"/admin/settings":               http.MethodPut,
	"/admin/test-song":              http.MethodPost,
	"/admin/update":                 http.MethodPost,
	"/admin/links/any?again":        http.MethodPatch,
	"/admin/youtube/lavalink":       http.MethodPost,
	"/admin/youtube/lavalink?again": http.MethodDelete,
	"/admin/youtube/cookies":        http.MethodPut,
	"/admin/youtube/cookies?again":  http.MethodDelete,
	"/admin/tidal":                  http.MethodPost,
	"/admin/tidal?again":            http.MethodDelete,
	"/admin/outside/mode":           http.MethodPut,
	"/admin/outside/tunnel":         http.MethodPut,
	"/admin/outside/tunnel?again":   http.MethodDelete,
	"/admin/outside/check":          http.MethodPost,
	"/admin/outside/address":        http.MethodDelete,
	"/admin/outside/page":           http.MethodPost,
	"/admin/outside/page?again":     http.MethodPut,
	"/admin/outside/page?off":       http.MethodDelete,
}

func TestEveryCallNeedsASession(t *testing.T) {
	for name, cookie := range map[string]*http.Cookie{
		"no cookie": nil, "a made-up cookie": {Name: cookieName, Value: "guess"}, "an empty one": {Name: cookieName},
	} {
		fixture := newFixture(t)
		fixture.signIn(t)
		fixture.cookie = cookie
		for address, method := range calls {
			if reply := fixture.send(method, address, "{}", nil); reply.Code != http.StatusUnauthorized {
				t.Errorf("%s with %s answered %d", address, name, reply.Code)
			}
		}
	}
}

func TestTheFirstVisitCreatesTheAccount(t *testing.T) {
	fixture := newFixture(t)
	if reply := fixture.send(http.MethodGet, "/admin/state", "", nil); !strings.Contains(reply.Body.String(), "no_account") {
		t.Fatalf("answered %s", reply.Body)
	}
	if reply := fixture.send(http.MethodPost, "/admin/session", `{}`, nil); reply.Code != http.StatusForbidden {
		t.Fatalf("signing in without an account answered %d", reply.Code)
	}
	for _, refused := range []string{
		`{}`, `{"userName":" ","password":"long enough"}`, `{"userName":"Host","password":"2 short"}`,
	} {
		if reply := fixture.send(http.MethodPost, "/admin/account", refused, nil); reply.Code != http.StatusBadRequest {
			t.Fatalf("%s answered %d", refused, reply.Code)
		}
	}

	fixture.signIn(t)
	if reply := fixture.send(http.MethodGet, "/admin/state", "", nil); reply.Code != http.StatusOK {
		t.Fatalf("with the new account, answered %d", reply.Code)
	}
	other := `{"userName":"Other","password":"another password"}`
	if reply := fixture.send(http.MethodPost, "/admin/account", other, nil); reply.Code != http.StatusConflict {
		t.Fatalf("a second account answered %d", reply.Code)
	}
}

func TestOnlyADirectAddressCreatesTheAccount(t *testing.T) {
	for host, want := range map[string]int{
		"localhost:26800":   http.StatusNoContent,
		"[::1]:26800":       http.StatusNoContent,
		"192.168.1.20":      http.StatusNoContent,
		"living-room-pc":    http.StatusForbidden,
		"example.org:26800": http.StatusNotFound,
		"localhost.example": http.StatusNotFound,
	} {
		reply := newFixture(t).send(http.MethodPost, "/admin/account", rightDetails, map[string]string{"Host": host})
		if reply.Code != want {
			t.Errorf("%s answered %d", host, reply.Code)
		}
	}
}

func TestTheAccountSurvivesARestartWithoutItsPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.json")
	account, err := OpenAccount(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := account.create("Host", "a test password"); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(content), "a test password") {
		t.Fatalf("the file holds the password, or %v", err)
	}
	reopened, err := OpenAccount(path)
	if err != nil || !reopened.exists() || !reopened.isRight("host", "a test password") {
		t.Fatalf("the account is lost, %v", err)
	}
}

func TestSignInAndOut(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	if !fixture.cookie.HttpOnly || fixture.cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("the cookie is too open: %v", fixture.cookie)
	}
	fixture.send(http.MethodDelete, "/admin/session", "", nil)
	if reply := fixture.send(http.MethodGet, "/admin/state", "", nil); reply.Code != http.StatusUnauthorized {
		t.Fatalf("signed out, answered %d", reply.Code)
	}

	for _, wrong := range []string{
		`{}`, `{"userName":"Host"}`, `{"userName":"Host","password":"A test password"}`,
		`{"userName":"Other","password":"a test password"}`,
	} {
		reply := fixture.send(http.MethodPost, "/admin/session", wrong, nil)
		if reply.Code != http.StatusForbidden || len(reply.Result().Cookies()) != 0 {
			t.Fatalf("%s answered %d", wrong, reply.Code)
		}
	}
	reply := fixture.send(http.MethodPost, "/admin/session", rightDetails, nil)
	if reply.Code != http.StatusNoContent || len(reply.Result().Cookies()) != 1 {
		t.Fatalf("answered %d", reply.Code)
	}
}

func TestGuessingThePasswordIsSlowedDown(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	statuses := make(chan int, 2*maxWrongSignIns)
	for range cap(statuses) {
		go func() {
			statuses <- fixture.send(http.MethodPost, "/admin/session", `{"userName":"Host","password":"wrong"}`, nil).Code
		}()
	}
	looked := 0
	for range cap(statuses) {
		if <-statuses == http.StatusForbidden {
			looked++
		}
	}
	if looked != maxWrongSignIns {
		t.Fatalf("looked at %d guesses", looked)
	}
	if reply := fixture.send(http.MethodPost, "/admin/session", rightDetails, nil); reply.Code != http.StatusTooManyRequests {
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
		if reply := fixture.send(http.MethodPost, "/admin/update", "", headers); reply.Code != http.StatusForbidden {
			t.Errorf("%v answered %d", headers, reply.Code)
		}
	}
	if fixture.updates.starts != 0 {
		t.Fatal("another website started an update")
	}
}

func TestStateHoldsNoKeys(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	reply := fixture.send(http.MethodGet, "/admin/state", "", nil).Body.String()
	if strings.Contains(strings.ToLower(reply), "hash") || strings.Contains(reply, linkKey) {
		t.Fatalf("answered %s", reply)
	}
	if !strings.Contains(reply, `"name":"First key"`) {
		t.Fatalf("answered %s", reply)
	}
}

func TestSwitchingOffAndRemovingALink(t *testing.T) {
	for name, stop := range map[string]func(*fixture, string) *httptest.ResponseRecorder{
		"switch off": func(fixture *fixture, id string) *httptest.ResponseRecorder {
			return fixture.send(http.MethodPatch, "/admin/links/"+id, `{"isOn":false}`, nil)
		},
		"remove": func(fixture *fixture, id string) *httptest.ResponseRecorder {
			return fixture.send(http.MethodDelete, "/admin/links/"+id, "", nil)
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

func TestANewKeyIsShownOnce(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	var created struct{ ID, Key string }
	reply := fixture.send(http.MethodPost, "/admin/links", "", nil)
	if err := json.Unmarshal(reply.Body.Bytes(), &created); err != nil || reply.Code != http.StatusCreated {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}

	if link, err := fixture.options.Links.Find(created.Key); err != nil || link.ID != created.ID {
		t.Fatalf("found %+v, %v", link, err)
	}
	if state := fixture.send(http.MethodGet, "/admin/state", "", nil).Body.String(); strings.Contains(state, created.Key) {
		t.Fatal("the key can be read again")
	}
}

func TestSettingsApplyAtOnce(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	body := `{"publicAddress":"https://music.example.com/","maxListeners":1,"cacheMegabytes":500}`
	reply := fixture.send(http.MethodPut, "/admin/settings", body, nil)
	if reply.Code != http.StatusOK || !strings.Contains(reply.Body.String(), `"https://music.example.com"`) {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}

	_, done, _ := fixture.options.Listeners.Start(t.Context(), "one")
	defer done()
	if _, _, isAllowed := fixture.options.Listeners.Start(t.Context(), "two"); isAllowed {
		t.Fatal("the new limit isn't used")
	}
	if reply := fixture.send(http.MethodPut, "/admin/settings", `{"maxListeners":0}`, nil); reply.Code != http.StatusBadRequest {
		t.Fatalf("no listeners answered %d", reply.Code)
	}
}

func TestExceptionsForOneKey(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	link := fixture.options.Links.All()[0]

	answer := fixture.send(http.MethodPatch, "/admin/links/"+link.ID, `{"exceptions":{"radio":false}}`, nil)
	if answer.Code != http.StatusNoContent {
		t.Fatalf("answered %d %s", answer.Code, answer.Body)
	}
	if isOn, isException := fixture.options.Links.All()[0].Exceptions[ability.Radio]; isOn || !isException {
		t.Error("the exception wasn't kept")
	}
	for _, body := range []string{`{}`, `{"exceptions":{"teleport":true}}`} {
		if answer := fixture.send(http.MethodPatch, "/admin/links/"+link.ID, body, nil); answer.Code != http.StatusBadRequest {
			t.Errorf("%s answered %d", body, answer.Code)
		}
	}
}
