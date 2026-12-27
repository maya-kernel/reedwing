package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/maya-kernel/reedwing/internal/outside"
	"github.com/maya-kernel/reedwing/internal/totp"
)

const (
	testAddress = "https://music.example.com"
	testSecret  = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
)

// outsideHeaders are what a proxy adds to a visit from one address.
func outsideHeaders(visitor string) map[string]string {
	return map[string]string{
		"Host": "music.example.com", "X-Forwarded-For": visitor, "X-Forwarded-Proto": "https",
	}
}

// newOutsideFixture has an account, a checked address and the page switched on there.
func newOutsideFixture(t *testing.T) *fixture {
	t.Helper()
	fixture := newFixture(t)
	fixture.signIn(t)
	fixture.cookie = nil
	fixture.useAddress(t, testAddress)
	if err := fixture.options.Account.setOutside(&outsideSignIn{Address: testAddress, CodeSecret: testSecret}); err != nil {
		t.Fatal(err)
	}
	return fixture
}

// useAddress puts a checked address in place, as if the check had passed.
func (fixture *fixture) useAddress(t *testing.T, address string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "outside.json")
	content := fmt.Sprintf(`{"mode":"proxy","addresses":{"proxy":%q}}`, address)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	access, err := outside.Open(outside.Options{Path: path, Port: "26800"})
	if err != nil {
		t.Fatal(err)
	}
	fixture.options.Outside = access
	mux := http.NewServeMux()
	AddRoutes(mux, fixture.options)
	fixture.handler = mux
}

func detailsWithCode(t *testing.T, password string, moment time.Time) string {
	t.Helper()
	code, err := totp.Code(testSecret, moment)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`{"userName":"Host","password":%q,"code":%q}`, password, code)
}

func (fixture *fixture) signInFrom(visitor, details string) *httptest.ResponseRecorder {
	return fixture.send(http.MethodPost, "/admin/session", details, outsideHeaders(visitor))
}

func TestThePageOpensOutsideOnlyWhereItWasSwitchedOn(t *testing.T) {
	fixture := newOutsideFixture(t)
	page := fixture.send(http.MethodGet, "/admin", "", outsideHeaders("203.0.113.7"))
	if !uses(page, "admin.js") || page.Header().Get("Strict-Transport-Security") == "" {
		t.Fatalf("the page answered %d with %v", page.Code, page.Header())
	}
	if start := fixture.send(http.MethodGet, "/", "", outsideHeaders("203.0.113.7")); !uses(start, "public.js") {
		t.Errorf("the start page answered %d", start.Code)
	}

	for name, change := range map[string]map[string]string{
		"another domain":  {"Host": "other.example.com"},
		"no HTTPS":        {"X-Forwarded-Proto": "http"},
		"unsaid HTTPS":    {"X-Forwarded-Proto": ""},
		"a home address":  {"Host": "127.0.0.1:26800"},
		"a public number": {"Host": "203.0.113.9"},
	} {
		headers := outsideHeaders("203.0.113.7")
		for header, value := range change {
			headers[header] = value
		}
		for _, address := range []string{"/admin", "/admin/state"} {
			if reply := fixture.send(http.MethodGet, address, "", headers); reply.Code != http.StatusNotFound {
				t.Errorf("%s with %s answered %d", address, name, reply.Code)
			}
		}
	}

	fixture.useAddress(t, "https://new.example.com")
	headers := outsideHeaders("203.0.113.7")
	headers["Host"] = "new.example.com"
	if reply := fixture.send(http.MethodGet, "/admin", "", headers); reply.Code != http.StatusNotFound {
		t.Errorf("a new address opened the page by itself: %d", reply.Code)
	}
}

func TestSigningInFromOutsideNeedsTheCode(t *testing.T) {
	fixture := newOutsideFixture(t)
	if reply := fixture.send(http.MethodGet, "/admin/state", "", outsideHeaders("203.0.113.7")); !strings.Contains(reply.Body.String(), "signed_out_outside") {
		t.Errorf("signed out, the state is %s", reply.Body)
	}

	right := detailsWithCode(t, "a test password", time.Now())
	for name, details := range map[string]string{
		"no code":          rightDetails,
		"an old code":      detailsWithCode(t, "a test password", time.Now().Add(-5*time.Minute)),
		"a wrong password": detailsWithCode(t, "a wrong password", time.Now()),
	} {
		reply := fixture.signInFrom("203.0.113.7", details)
		if reply.Code != http.StatusForbidden || len(reply.Result().Cookies()) != 0 {
			t.Errorf("%s answered %d", name, reply.Code)
		}
	}

	reply := fixture.signInFrom("203.0.113.7", right)
	if reply.Code != http.StatusNoContent || len(reply.Result().Cookies()) != 1 {
		t.Fatalf("the right details answered %d %s", reply.Code, reply.Body)
	}
	cookie := reply.Result().Cookies()[0]
	if cookie.Name != outsideCookieName || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Domain != "" {
		t.Errorf("the cookie is too open: %v", cookie)
	}
	if reply := fixture.signInFrom("203.0.113.8", right); reply.Code != http.StatusForbidden {
		t.Errorf("the same code worked twice: %d", reply.Code)
	}

	fixture.cookie = cookie
	state := fixture.send(http.MethodGet, "/admin/state", "", outsideHeaders("203.0.113.7"))
	if state.Code != http.StatusOK || !strings.Contains(state.Body.String(), `"isAtHome":false`) {
		t.Errorf("signed in, the state answered %d %s", state.Code, state.Body)
	}
	if strings.Contains(state.Body.String(), testSecret) {
		t.Error("the state shows the secret for the codes")
	}
}

func TestSessionsDontMoveBetweenHomeAndOutside(t *testing.T) {
	fixture := newOutsideFixture(t)
	atHome := fixture.send(http.MethodPost, "/admin/session", rightDetails, nil).Result().Cookies()[0]
	fromOutside := fixture.signInFrom("203.0.113.7", detailsWithCode(t, "a test password", time.Now())).Result().Cookies()[0]
	for name, test := range map[string]struct {
		cookie  *http.Cookie
		headers map[string]string
	}{
		"home, used outside":    {&http.Cookie{Name: outsideCookieName, Value: atHome.Value}, outsideHeaders("203.0.113.7")},
		"outside, used at home": {&http.Cookie{Name: cookieName, Value: fromOutside.Value}, nil},
	} {
		fixture.cookie = test.cookie
		if reply := fixture.send(http.MethodGet, "/admin/state", "", test.headers); reply.Code != http.StatusUnauthorized {
			t.Errorf("a session from %s answered %d", name, reply.Code)
		}
	}
}

func TestWhatDecidesWhoGetsInStaysAtHome(t *testing.T) {
	fixture := newOutsideFixture(t)
	fixture.cookie = fixture.signInFrom("203.0.113.7", detailsWithCode(t, "a test password", time.Now())).Result().Cookies()[0]
	for address, method := range calls {
		isHomeOnly := strings.HasPrefix(address, "/admin/outside/") || address == "/admin/youtube/cookies"
		reply := fixture.send(method, address, "{}", outsideHeaders("203.0.113.7"))
		if isRefused := strings.Contains(reply.Body.String(), "only_at_home"); isRefused != isHomeOnly {
			t.Errorf("%s %s answered %d %s", method, address, reply.Code, reply.Body)
		}
	}
	if reply := fixture.send(http.MethodPost, "/admin/account", rightDetails, outsideHeaders("203.0.113.7")); reply.Code != http.StatusForbidden {
		t.Errorf("creating an account answered %d", reply.Code)
	}
}

func TestGuessingFromOutsideOnlySlowsTheGuesser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newOutsideFixture(t)
		guess := `{"userName":"Host","password":"a guess","code":"000000"}`
		for number := range 200 {
			visitor := fmt.Sprintf("198.51.100.%d", number)
			for range maxOutsideSignIns {
				if reply := fixture.signInFrom(visitor, guess); reply.Code != http.StatusForbidden {
					t.Fatalf("a guess answered %d", reply.Code)
				}
			}
			reply := fixture.signInFrom("8.8.8.8, "+visitor, guess)
			if reply.Code != http.StatusTooManyRequests || reply.Header().Get("Retry-After") != "900" {
				t.Fatalf("too many guesses answered %d %v", reply.Code, reply.Header())
			}
		}

		if reply := fixture.send(http.MethodPost, "/admin/session", rightDetails, nil); reply.Code != http.StatusNoContent {
			t.Errorf("meanwhile at home, signing in answered %d", reply.Code)
		}
		right := detailsWithCode(t, "a test password", time.Now())
		if reply := fixture.signInFrom("203.0.113.7", right); reply.Code != http.StatusNoContent {
			t.Errorf("meanwhile elsewhere, signing in answered %d", reply.Code)
		}
		time.Sleep(outsideSignInPeriod)
		right = detailsWithCode(t, "a test password", time.Now())
		if reply := fixture.signInFrom("198.51.100.1", right); reply.Code != http.StatusNoContent {
			t.Errorf("after the wait, signing in answered %d", reply.Code)
		}
	})
}

func TestTooManyRequestsFromOneVisitor(t *testing.T) {
	fixture := newOutsideFixture(t)
	for range maxOutsideRequests {
		fixture.send(http.MethodGet, "/admin/state", "", outsideHeaders("203.0.113.7"))
	}
	for visitor, want := range map[string]int{"203.0.113.7": http.StatusTooManyRequests, "203.0.113.8": http.StatusUnauthorized} {
		if reply := fixture.send(http.MethodGet, "/admin/state", "", outsideHeaders(visitor)); reply.Code != want {
			t.Errorf("%s got %d", visitor, reply.Code)
		}
	}
}

func TestOtherWebsitesCannotUseTheOutsidePage(t *testing.T) {
	fixture := newOutsideFixture(t)
	headers := outsideHeaders("203.0.113.7")
	headers["Origin"] = "https://example.org"
	if reply := fixture.send(http.MethodPost, "/admin/session", rightDetails, headers); reply.Code != http.StatusForbidden ||
		strings.Contains(reply.Body.String(), "wrong_sign_in") {
		t.Errorf("another website got %d %s", reply.Code, reply.Body)
	}
}

func TestSwitchingThePageOnAndOff(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	if reply := fixture.send(http.MethodPost, "/admin/outside/page", "", nil); reply.Code != http.StatusConflict {
		t.Errorf("without a way in, preparing answered %d", reply.Code)
	}
	if reply := fixture.send(http.MethodPut, "/admin/outside/page", `{"code":"123456"}`, nil); reply.Code != http.StatusConflict {
		t.Errorf("without preparing, opening answered %d", reply.Code)
	}

	fixture = newOutsideFixture(t)
	fromOutside := fixture.signInFrom("203.0.113.7", detailsWithCode(t, "a test password", time.Now())).Result().Cookies()[0]
	fixture.cookie = fixture.send(http.MethodPost, "/admin/session", rightDetails, nil).Result().Cookies()[0]
	isOpen := func() bool {
		var state struct{ IsOpenOutside bool }
		reply := fixture.send(http.MethodGet, "/admin/state", "", nil)
		if err := json.Unmarshal(reply.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		return state.IsOpenOutside
	}
	if !isOpen() {
		t.Error("switched on, the page says it is closed")
	}
	if reply := fixture.send(http.MethodDelete, "/admin/outside/page", "", nil); reply.Code != http.StatusNoContent || isOpen() {
		t.Fatalf("switching off answered %d", reply.Code)
	}

	// Switched on again, nobody from before is still signed in.
	if err := fixture.options.Account.setOutside(&outsideSignIn{Address: testAddress, CodeSecret: testSecret}); err != nil {
		t.Fatal(err)
	}
	fixture.cookie = fromOutside
	if reply := fixture.send(http.MethodGet, "/admin/state", "", outsideHeaders("203.0.113.7")); reply.Code != http.StatusUnauthorized {
		t.Errorf("an old session answered %d", reply.Code)
	}
}
