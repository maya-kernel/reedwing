package youtube

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	realLine = "2026-12-26 10:00:00  INFO d.l.youtube.http.YoutubeOauth2Handler    : OAUTH INTEGRATION: To give " +
		"youtube-source access to your account, go to https://www.google.com/device and enter code "
	searchLine = "2026-12-26 10:00:00  INFO lavalink.server.io.RequestLoggingFilter  : "
)

var errRefused = errors.New("refused")

type fakeLavalink struct {
	logPath string
	// codes are written to the log, one for each start.
	codes     []string
	inUse     string
	applied   []string
	isRefused bool
	isGone    bool
}

func (lavalink *fakeLavalink) StartLogin(context.Context) error {
	code := lavalink.codes[0]
	lavalink.codes = lavalink.codes[1:]
	log, _ := os.ReadFile(lavalink.logPath)
	return os.WriteFile(lavalink.logPath, append(log, realLine+code+"\n"...), 0o600)
}

func (lavalink *fakeLavalink) LoginToken(context.Context) (string, error) {
	if lavalink.isGone {
		return "", errRefused
	}
	return lavalink.inUse, nil
}

func (lavalink *fakeLavalink) UseLoginToken(_ context.Context, token string) error {
	lavalink.applied = append(lavalink.applied, token)
	if lavalink.isRefused {
		return errRefused
	}
	lavalink.inUse = token
	return nil
}

func newLogin(t *testing.T) (*Login, *fakeLavalink) {
	t.Helper()
	folder := t.TempDir()
	lavalink := &fakeLavalink{logPath: filepath.Join(folder, "lavalink.log"), codes: []string{"AAA-BBB-CCC", "DDD-EEE-FFF"}}
	login, err := OpenLogin(lavalink, filepath.Join(folder, "youtube.json"), lavalink.logPath)
	if err != nil {
		t.Fatal(err)
	}
	return login, lavalink
}

func TestSigningIn(t *testing.T) {
	login, lavalink := newLogin(t)
	for _, want := range []string{"AAA-BBB-CCC", "DDD-EEE-FFF"} {
		if err := login.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if code := login.State().Code; code == nil || code.Text != want || code.Address != "https://www.google.com/device" {
			t.Fatalf("got the code %+v", code)
		}
	}
	login.look(t.Context())
	if state := login.State(); state.Code == nil || state.IsSignedIn {
		t.Fatalf("before entering the code: %+v", state)
	}

	lavalink.inUse = "token"
	login.look(t.Context())
	if state := login.State(); state.Code != nil || !state.IsSignedIn || state.IsRefused {
		t.Fatalf("after entering the code: %+v", state)
	}
	if reopened, err := OpenLogin(lavalink, login.path, login.logPath); err != nil || !reopened.State().IsSignedIn {
		t.Fatalf("the account is lost after a restart, %v", err)
	}
}

func TestARestartWhileSomeoneEntersTheCode(t *testing.T) {
	login, lavalink := newLogin(t)
	if err := login.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenLogin(lavalink, login.path, login.logPath)
	if err != nil || reopened.State().Code == nil {
		t.Fatalf("the code is lost, %v", err)
	}

	lavalink.inUse = "token"
	reopened.look(t.Context())
	if state := reopened.State(); !state.IsSignedIn || state.Code != nil {
		t.Fatalf("after entering the code: %+v", state)
	}
}

func TestLavalinkGetsItsAccountBack(t *testing.T) {
	login, lavalink := newLogin(t)
	if err := login.keep("token"); err != nil {
		t.Fatal(err)
	}
	login.look(t.Context())
	lavalink.isGone = true
	login.look(t.Context())
	lavalink.isGone = false
	login.look(t.Context())
	if len(lavalink.applied) != 1 || lavalink.inUse != "token" {
		t.Fatalf("applied %q", lavalink.applied)
	}
}

func TestARefusedAccountIsNotTriedAllTheTime(t *testing.T) {
	login, lavalink := newLogin(t)
	if err := login.keep("token"); err != nil {
		t.Fatal(err)
	}
	lavalink.isRefused = true
	for range 3 {
		login.look(t.Context())
	}
	if state := login.State(); !state.IsRefused || !state.IsSignedIn || len(lavalink.applied) != 1 {
		t.Fatalf("applied %d times, %+v", len(lavalink.applied), state)
	}

	lavalink.isRefused = false
	login.checkedAt = time.Now().Add(-checkEvery)
	login.look(t.Context())
	if state := login.State(); state.IsRefused {
		t.Fatalf("still refused: %+v", state)
	}
}

func TestSigningOut(t *testing.T) {
	login, lavalink := newLogin(t)
	if err := login.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := login.End(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Someone enters the code after all.
	lavalink.inUse = "late token"
	login.look(t.Context())
	if state := login.State(); state.IsSignedIn || state.Code != nil || lavalink.inUse != "" {
		t.Fatalf("still signed in: %+v", state)
	}
}

func TestAnOldCodeGoesAway(t *testing.T) {
	login, _ := newLogin(t)
	if err := login.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	login.saved.CodeEnds = time.Now().Add(-time.Second)
	login.look(t.Context())
	if login.State().Code != nil {
		t.Fatal("the code is still there")
	}
}

func TestSearchesCannotFakeACode(t *testing.T) {
	login, lavalink := newLogin(t)
	for name, line := range map[string]string{
		"the words alone":     "go to https://www.google.com/device and enter code BAD-BAD-BAD",
		"a whole line":        searchLine + realLine + "BAD-BAD-BAD",
		"another website":     strings.Replace(realLine, "www.google.com", "www.example.com", 1) + "BAD-BAD-BAD",
		"a lookalike":         strings.Replace(realLine, "www.google.com", "www.google.com.example", 1) + "BAD-BAD-BAD",
		"more after the code": realLine + "BAD-BAD-BAD and more",
	} {
		if err := os.WriteFile(lavalink.logPath, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, err := login.lastCode(); err == nil {
			t.Errorf("%s gave %+v", name, code)
		}
	}
}

func TestRunNoticesAStartAtOnce(t *testing.T) {
	login, _ := newLogin(t)
	if err := login.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-login.hasStarted:
	default:
		t.Fatal("Run would only look after its long pause")
	}
}
