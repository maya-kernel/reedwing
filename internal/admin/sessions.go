package admin

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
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
	keyHash [sha256.Size]byte
	mutex   sync.Mutex
	endings map[string]time.Time
}

func newSessions(key string) *sessions {
	return &sessions{keyHash: sha256.Sum256([]byte(key)), endings: map[string]time.Time{}}
}

func (sessions *sessions) isRightKey(key string) bool {
	given := sha256.Sum256([]byte(key))
	return subtle.ConstantTimeCompare(given[:], sessions.keyHash[:]) == 1
}

func (sessions *sessions) start(writer http.ResponseWriter) {
	session := rand.Text()
	sessions.mutex.Lock()
	defer sessions.mutex.Unlock()

	for old, ending := range sessions.endings {
		if time.Now().After(ending) {
			delete(sessions.endings, old)
		}
	}
	sessions.endings[session] = time.Now().Add(sessionLifetime)
	setCookie(writer, session, int(sessionLifetime.Seconds()))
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
	setCookie(writer, "", -1)
}

// setCookie leaves out Secure: the page is opened over plain HTTP on the computer
// Reedwing runs on.
func setCookie(writer http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(writer, &http.Cookie{
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}
