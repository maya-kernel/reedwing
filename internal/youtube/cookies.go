package youtube

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/jsonfile"
)

const (
	// A cookies.txt has a line for each cookie, with these fields between tabs:
	// domain, subdomains, path, secure, expiry, name and value.
	cookieFields = 7
	domainField  = 0
	expiryField  = 4
	nameField    = 5

	cookieFileStart = "# Netscape HTTP Cookie File\n"
	httpOnlyMark    = "#HttpOnly_"
	cookieDomain    = "youtube.com"
	// Only browsers that are signed in have this one.
	accountCookie = "LOGIN_INFO"
)

// ErrNoAccount means a file has no cookies of a signed-in YouTube account.
var ErrNoAccount = errors.New("the file has no YouTube account")

// Cookies keeps the cookies of a YouTube account for yt-dlp. They are as good as a
// password, so nothing sends them back to the page. It is safe for concurrent use.
type Cookies struct {
	path string

	mutex     sync.Mutex
	saved     savedCookies
	isRefused bool
}

type savedCookies struct {
	// Text is a whole cookies.txt, or empty.
	Text string `json:"text"`
}

// CookieState is what the admin page may know about the cookies.
type CookieState struct {
	IsSignedIn bool `json:"isSignedIn"`
	// IsRefused means YouTube didn't accept them the last time.
	IsRefused bool `json:"isRefused"`
}

// OpenCookies reads the file, which is missing until there are cookies.
func OpenCookies(path string) (*Cookies, error) {
	cookies := &Cookies{path: path}
	return cookies, jsonfile.Read(path, &cookies.saved)
}

// State says whether there are cookies and whether they work.
func (cookies *Cookies) State() CookieState {
	cookies.mutex.Lock()
	defer cookies.mutex.Unlock()
	return CookieState{IsSignedIn: cookies.saved.Text != "", IsRefused: cookies.isRefused}
}

// Save keeps YouTube's cookies out of a cookies.txt, and nothing of other websites.
func (cookies *Cookies) Save(file string) error {
	text, err := onlyYouTube(file, time.Now())
	if err != nil {
		return err
	}
	return cookies.keep(savedCookies{Text: text})
}

// Remove forgets the cookies.
func (cookies *Cookies) Remove() error {
	return cookies.keep(savedCookies{})
}

func (cookies *Cookies) keep(wanted savedCookies) error {
	cookies.mutex.Lock()
	defer cookies.mutex.Unlock()
	if err := jsonfile.Write(cookies.path, wanted); err != nil {
		return err
	}
	cookies.saved, cookies.isRefused = wanted, false
	return nil
}

// Copy writes the cookies to a file for one run of yt-dlp, which changes the file it is
// given. The path is empty when there are none. Call remove after the run.
func (cookies *Cookies) Copy() (path string, remove func(), err error) {
	cookies.mutex.Lock()
	text := cookies.saved.Text
	cookies.mutex.Unlock()
	if text == "" {
		return "", func() {}, nil
	}

	// Only this user can read it: CreateTemp makes private files.
	file, err := os.CreateTemp("", "cookies-")
	if err != nil {
		return "", nil, err
	}
	remove = func() { _ = os.Remove(file.Name()) }
	_, writeErr := file.WriteString(text)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		remove()
		return "", nil, err
	}
	return file.Name(), remove, nil
}

// Report remembers whether YouTube accepted the cookies.
func (cookies *Cookies) Report(wereAccepted bool) {
	cookies.mutex.Lock()
	defer cookies.mutex.Unlock()
	cookies.isRefused = cookies.saved.Text != "" && !wereAccepted
}

func onlyYouTube(file string, now time.Time) (string, error) {
	hasAccount := false
	var kept strings.Builder
	kept.WriteString(cookieFileStart)
	for line := range strings.Lines(file) {
		line = strings.TrimRight(line, "\r\n")
		fields := strings.Split(strings.TrimPrefix(line, httpOnlyMark), "\t")
		if len(fields) != cookieFields || !isYouTube(fields[domainField]) || isExpired(fields[expiryField], now) {
			continue
		}
		hasAccount = hasAccount || fields[nameField] == accountCookie
		kept.WriteString(line + "\n")
	}

	if !hasAccount {
		return "", ErrNoAccount
	}
	return kept.String(), nil
}

func isYouTube(domain string) bool {
	domain = strings.ToLower(domain)
	return domain == cookieDomain || strings.HasSuffix(domain, "."+cookieDomain)
}

// isExpired is false for cookies without an expiry, which last as long as a browser is
// open.
func isExpired(expiry string, now time.Time) bool {
	seconds, err := strconv.ParseInt(expiry, 10, 64)
	return err == nil && seconds > 0 && time.Unix(seconds, 0).Before(now)
}
