package admin

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

func TestVisitorsFromOutsideHaveNoAdminPage(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	for name, headers := range map[string]map[string]string{
		"a domain":         {"Host": "music.example.com"},
		"a public address": {"Host": "203.0.113.7:26800"},
		"a proxy":          {"X-Forwarded-For": "203.0.113.7"},
		"a tunnel":         {"Cf-Connecting-Ip": "203.0.113.7"},
	} {
		for address, method := range calls {
			if reply := fixture.send(method, address, "{}", headers); reply.Code != http.StatusNotFound {
				t.Errorf("%s answers %s with %d", address, name, reply.Code)
			}
		}
		for _, address := range []string{"/admin/account", "/admin/session"} {
			if reply := fixture.send(http.MethodPost, address, rightDetails, headers); reply.Code != http.StatusNotFound {
				t.Errorf("%s answers %s with %d", address, name, reply.Code)
			}
		}
		page := fixture.send(http.MethodGet, "/", "", headers)
		if !uses(page, "public.js") || uses(page, "admin.js") {
			t.Errorf("%s doesn't get the page for making links, but %d", name, page.Code)
		}
	}
	if page := fixture.send(http.MethodGet, "/", "", nil); !uses(page, "admin.js") {
		t.Errorf("at home, the admin page answered %d", page.Code)
	}
}

// uses says whether an answer is the page that runs a script.
func uses(page *httptest.ResponseRecorder, script string) bool {
	address := regexp.MustCompile(`"/assets/[0-9a-f]+/` + regexp.QuoteMeta(script) + `"`)
	return page.Code == http.StatusOK && address.MatchString(page.Body.String())
}
