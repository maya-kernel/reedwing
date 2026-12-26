package admin

import (
	"net/http"
	"strings"
	"testing"
)

func TestChoosingAWayIn(t *testing.T) {
	fixture := newFixture(t)
	fixture.signIn(t)
	for name, test := range map[string]struct {
		method, address, body string
		want                  int
		words                 string
	}{
		"a check too early": {http.MethodPost, "check", `{"address":"music.example.com"}`, http.StatusConflict, "Choose how"},
		"an unknown way":    {http.MethodPut, "mode", `{"mode":"magic"}`, http.StatusBadRequest, "no such way"},
		"not a token":       {http.MethodPut, "tunnel", `{"command":"hello"}`, http.StatusBadRequest, "isn't a tunnel token"},
	} {
		reply := fixture.send(test.method, "/admin/outside/"+test.address, test.body, nil)
		if reply.Code != test.want || !strings.Contains(reply.Body.String(), test.words) {
			t.Errorf("%s answered %d %s", name, reply.Code, reply.Body)
		}
	}

	if reply := fixture.send(http.MethodPut, "/admin/outside/mode", `{"mode":"proxy"}`, nil); reply.Code != http.StatusNoContent {
		t.Fatalf("choosing the proxy answered %d", reply.Code)
	}
	reply := fixture.send(http.MethodPost, "/admin/outside/check", `{"address":"nowhere"}`, nil)
	if reply.Code != http.StatusOK || !strings.Contains(reply.Body.String(), `"isWorking":false`) {
		t.Errorf("a wrong address answered %d %s", reply.Code, reply.Body)
	}
	state := fixture.send(http.MethodGet, "/admin/state", "", nil).Body.String()
	if !strings.Contains(state, `"outside":{"mode":"proxy","address":""`) || strings.Contains(state, "secret") {
		t.Errorf("the state is %s", state)
	}
}
