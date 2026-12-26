package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

const (
	codeLine = "2026-12-26 10:00:00  INFO d.l.youtube.http.YoutubeOauth2Handler    : OAUTH INTEGRATION: To give " +
		"youtube-source access to your account, go to https://www.google.com/device and enter code ABC-DEF-GHI\n"
	secretValue = "a-secret-cookie-value"
	cookieFile  = ".youtube.com\tTRUE\t/\tTRUE\t0\tLOGIN_INFO\t" + secretValue + "\n"
)

// fakeLavalink writes a code to its log like the real one.
type fakeLavalink struct {
	logPath  string
	isSilent bool
}

func (lavalink *fakeLavalink) StartLogin(context.Context) error {
	if lavalink.isSilent {
		return context.DeadlineExceeded
	}
	return os.WriteFile(lavalink.logPath, []byte(codeLine), 0o600)
}

func (*fakeLavalink) LoginToken(context.Context) (string, error)  { return "", nil }
func (*fakeLavalink) UseLoginToken(context.Context, string) error { return nil }

type fakeChecker struct{ checks int }

func (checker *fakeChecker) CheckAccount(context.Context) error {
	checker.checks++
	return nil
}

func TestSigningLavalinkIn(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	if reply := fixture.send(http.MethodPost, "/admin/youtube/lavalink", "", nil); reply.Code != http.StatusNoContent {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}
	state := fixture.send(http.MethodGet, "/admin/state", "", nil).Body.String()
	if !strings.Contains(state, `"text":"ABC-DEF-GHI"`) || !strings.Contains(state, `"address":"https://www.google.com/device"`) {
		t.Fatalf("no code in %s", state)
	}

	if reply := fixture.send(http.MethodDelete, "/admin/youtube/lavalink", "", nil); reply.Code != http.StatusNoContent {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}
	if state := fixture.send(http.MethodGet, "/admin/state", "", nil).Body.String(); strings.Contains(state, "ABC-DEF-GHI") {
		t.Fatal("the code is still there")
	}
}

func TestNoCodeSaysSo(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	fixture.lavalink.isSilent = true
	if reply := fixture.send(http.MethodPost, "/admin/youtube/lavalink", "", nil); reply.Code != http.StatusBadGateway {
		t.Fatalf("answered %d", reply.Code)
	}
}

func TestCookiesAreNeverShownAgain(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	if reply := fixture.send(http.MethodPut, "/admin/youtube/cookies", cookieBody(t, cookieFile), nil); reply.Code != http.StatusNoContent {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}
	if fixture.checker.checks != 1 {
		t.Errorf("checked %d times", fixture.checker.checks)
	}

	state := fixture.send(http.MethodGet, "/admin/state", "", nil).Body.String()
	if !strings.Contains(state, `"cookies":{"isSignedIn":true`) || strings.Contains(state, secretValue) {
		t.Fatalf("answered %s", state)
	}
	fixture.send(http.MethodDelete, "/admin/youtube/cookies", "", nil)
	if fixture.options.Cookies.State().IsSignedIn {
		t.Fatal("the cookies are still there")
	}
}

func TestCookiesOnlyArriveInPrivate(t *testing.T) {
	for name, test := range map[string]struct {
		headers map[string]string
		want    int
	}{
		"this computer":       {map[string]string{"Host": "localhost:26800"}, http.StatusNoContent},
		"HTTPS":               {map[string]string{"Host": "music.example.com", "X-Forwarded-Proto": "https"}, http.StatusNoContent},
		"the home network":    {map[string]string{"Host": "192.168.1.20:26800"}, http.StatusForbidden},
		"a website over HTTP": {map[string]string{"Host": "music.example.com"}, http.StatusForbidden},
	} {
		fixture := newFixture(t)
		fixture.signIn(t)
		reply := fixture.send(http.MethodPut, "/admin/youtube/cookies", cookieBody(t, cookieFile), test.headers)
		if reply.Code != test.want {
			t.Errorf("%s answered %d", name, reply.Code)
		}
		if isKept := fixture.options.Cookies.State().IsSignedIn; isKept != (test.want == http.StatusNoContent) {
			t.Errorf("%s: kept is %v", name, isKept)
		}
	}
}

func TestAFileWithoutAnAccountIsRefused(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	reply := fixture.send(http.MethodPut, "/admin/youtube/cookies", cookieBody(t, "not cookies"), nil)
	if reply.Code != http.StatusBadRequest || !strings.Contains(reply.Body.String(), "no_youtube_account") {
		t.Fatalf("answered %d %s", reply.Code, reply.Body)
	}
}

func cookieBody(t *testing.T, file string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"file": file})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
