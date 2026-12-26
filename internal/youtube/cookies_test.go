package youtube

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	loginCookie   = ".youtube.com\tTRUE\t/\tTRUE\t0\tLOGIN_INFO\tlogin"
	hiddenCookie  = "#HttpOnly_.youtube.com\tTRUE\t/\tTRUE\t99999999999\t__Secure-3PSID\thidden"
	expiredCookie = ".youtube.com\tTRUE\t/\tTRUE\t1000\tOLD\told"
	otherCookie   = ".example.com\tTRUE\t/\tTRUE\t0\tLOGIN_INFO\tother"
	lookalike     = ".notyoutube.com\tTRUE\t/\tTRUE\t0\tLOGIN_INFO\tlookalike"
)

func TestOnlyCookiesOfYouTubeAreKept(t *testing.T) {
	file := strings.Join([]string{
		"# Netscape HTTP Cookie File", "", loginCookie, hiddenCookie, expiredCookie, otherCookie, lookalike,
	}, "\r\n")
	kept, err := onlyYouTube(file, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if want := cookieFileStart + loginCookie + "\n" + hiddenCookie + "\n"; kept != want {
		t.Fatalf("kept %q", kept)
	}
}

func TestFilesWithoutAnAccount(t *testing.T) {
	for name, file := range map[string]string{
		"nothing": "", "other text": "hello\nthere", "signed out": hiddenCookie, "another website": otherCookie,
		"a lookalike": lookalike,
	} {
		if _, err := onlyYouTube(file, time.Now()); !errors.Is(err, ErrNoAccount) {
			t.Errorf("%s gave %v", name, err)
		}
	}
}

func TestCookiesSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	cookies := openCookies(t, path)
	if err := cookies.Save(loginCookie); err != nil {
		t.Fatal(err)
	}
	if err := cookies.Save("not cookies"); err == nil || !cookies.State().IsSignedIn {
		t.Fatal("a wrong file replaced the cookies")
	}

	reopened := openCookies(t, path)
	copied, remove, err := reopened.Copy()
	if err != nil {
		t.Fatal(err)
	}
	if text, err := os.ReadFile(copied); err != nil || !strings.Contains(string(text), loginCookie) {
		t.Fatalf("copied %q, %v", text, err)
	}
	remove()
	if _, err := os.Stat(copied); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the copy is still there")
	}

	if err := reopened.Remove(); err != nil {
		t.Fatal(err)
	}
	if text, err := os.ReadFile(path); err != nil || strings.Contains(string(text), "login") {
		t.Fatalf("the file still has %q, %v", text, err)
	}
	if path, _, err := openCookies(t, path).Copy(); path != "" || err != nil {
		t.Fatalf("copied %q, %v", path, err)
	}
}

func TestRefusedCookies(t *testing.T) {
	cookies := openCookies(t, filepath.Join(t.TempDir(), "cookies.json"))
	cookies.Report(false)
	if cookies.State().IsRefused {
		t.Fatal("no cookies were refused")
	}
	if err := cookies.Save(loginCookie); err != nil {
		t.Fatal(err)
	}
	cookies.Report(false)
	if !cookies.State().IsRefused {
		t.Fatal("the refusal is forgotten")
	}
	if err := cookies.Save(loginCookie); err != nil || cookies.State().IsRefused {
		t.Fatalf("new cookies start refused, %v", err)
	}
}

func openCookies(t *testing.T, path string) *Cookies {
	t.Helper()
	cookies, err := OpenCookies(path)
	if err != nil {
		t.Fatal(err)
	}
	return cookies
}
