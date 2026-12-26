package admin

import (
	"crypto/rand"
	"net/http"
	"sync"
	"time"
)

const (
	cookieName      = "reedwing_admin"
	sessionLifetime = 30 * 24 * time.Hour
)

// sessions remembers who is signed in, until Reedwing stops.
type sessions struct {
	mutex   sync.Mutex
	endings map[string]time.Time
}

func newSessions() *sessions {
	return &sessions{endings: map[string]time.Time{}}
}

func (sessions *sessions) start(writer http.ResponseWriter, request *http.Request) {
	session := rand.Text()
	sessions.mutex.Lock()
	defer sessions.mutex.Unlock()

	for old, ending := range sessions.endings {
		if time.Now().After(ending) {
			delete(sessions.endings, old)
		}
	}
	sessions.endings[session] = time.Now().Add(sessionLifetime)
	setCookie(writer, request, session, int(sessionLifetime.Seconds()))
}

func (sessions *sessions) isSignedIn(request *http.Request) bool {
	cookie, err := request.Cookie(cookieName)
	if err != nil {
		return false
	}

	sessions.mutex.Lock()
	defer sessions.mutex.Unlock()
	return time.Now().Before(sessions.endings[cookie.Value])
}

func (sessions *sessions) end(writer http.ResponseWriter, request *http.Request) {
	if cookie, err := request.Cookie(cookieName); err == nil {
		sessions.mutex.Lock()
		delete(sessions.endings, cookie.Value)
		sessions.mutex.Unlock()
	}
	setCookie(writer, request, "", -1)
}

func setCookie(writer http.ResponseWriter, request *http.Request, value string, maxAge int) {
	http.SetCookie(writer, &http.Cookie{
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		// Reedwing itself only speaks plain HTTP. A reverse proxy says when it used HTTPS.
		Secure:   request.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteStrictMode,
	})
}
