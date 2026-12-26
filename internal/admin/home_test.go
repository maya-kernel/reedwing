package admin

import (
	"net/http"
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
		if page.Code != http.StatusFound || page.Header().Get("Location") != "/configure" {
			t.Errorf("the page answers %s with %d and leads to %q", name, page.Code, page.Header().Get("Location"))
		}
	}
	if page := fixture.send(http.MethodGet, "/", "", nil); page.Code != http.StatusOK {
		t.Errorf("at home, the page answered %d", page.Code)
	}
}
