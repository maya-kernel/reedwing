package admin

import (
	"crypto/rand"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/outside"
)

const (
	cookieName = "reedwing_admin"
	// Browsers accept this start only for cookies that need HTTPS and belong to one address.
	outsideCookieName = "__Host-" + cookieName
	sessionLifetime   = 30 * 24 * time.Hour
)

// sessions remembers who is signed in, until Reedwing stops. Signing in at home needs no code,
// so a session from there doesn't count outside.
type sessions struct {
	mutex sync.Mutex
	byID  map[string]session
}

type session struct {
	isFromHome bool
	ending     time.Time
}

func newSessions() *sessions {
	return &sessions{byID: map[string]session{}}
}

func (sessions *sessions) start(writer http.ResponseWriter, request *http.Request) {
	id := rand.Text()
	sessions.mutex.Lock()
	defer sessions.mutex.Unlock()

	maps.DeleteFunc(sessions.byID, func(_ string, old session) bool { return time.Now().After(old.ending) })
	sessions.byID[id] = session{isFromHome: outside.IsFromHome(request), ending: time.Now().Add(sessionLifetime)}
	setCookie(writer, request, id, int(sessionLifetime.Seconds()))
}

func (sessions *sessions) isSignedIn(request *http.Request) bool {
	cookie, err := request.Cookie(cookieNameFor(request))
	if err != nil {
		return false
	}

	sessions.mutex.Lock()
	defer sessions.mutex.Unlock()
	session, isKnown := sessions.byID[cookie.Value]
	return isKnown && session.isFromHome == outside.IsFromHome(request) && time.Now().Before(session.ending)
}

func (sessions *sessions) end(writer http.ResponseWriter, request *http.Request) {
	if cookie, err := request.Cookie(cookieNameFor(request)); err == nil {
		sessions.mutex.Lock()
		delete(sessions.byID, cookie.Value)
		sessions.mutex.Unlock()
	}
	setCookie(writer, request, "", -1)
}

// endOutside signs out every device that isn't at home.
func (sessions *sessions) endOutside() {
	sessions.mutex.Lock()
	defer sessions.mutex.Unlock()
	maps.DeleteFunc(sessions.byID, func(_ string, session session) bool { return !session.isFromHome })
}

func cookieNameFor(request *http.Request) string {
	if outside.IsFromHome(request) {
		return cookieName
	}
	return outsideCookieName
}

func setCookie(writer http.ResponseWriter, request *http.Request, value string, maxAge int) {
	http.SetCookie(writer, &http.Cookie{
		Name:     cookieNameFor(request),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   !outside.IsFromHome(request),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}
