package outside

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCleanOrigin(t *testing.T) {
	for typed, wanted := range map[string]string{
		"music.example.com":                   "https://music.example.com",
		"https://Music.Example.com./here?x=1": "https://music.example.com",
		"http://music.example.com:8080":       "http://music.example.com:8080",
		"https://music.example.com:443":       "https://music.example.com",
		"":                                    "",
		"localhost":                           "",
		"ftp://music.example.com":             "",
		"https://me:secret@music.example.com": "",
		"not a web address.":                  "",
	} {
		if origin, isAddress := cleanOrigin(typed); origin != wanted || isAddress != (wanted != "") {
			t.Errorf("%q became %q, not %q", typed, origin, wanted)
		}
	}
}

func TestOnlyThisReedwingPassesTheCheck(t *testing.T) {
	access, other := newAccess(t), newAccess(t)
	access.leadTo(serveChecks(t, access))
	if problem := access.ask(t.Context(), "http://music.example.com"); problem != "" {
		t.Errorf("its own address has the problem %q", problem)
	}
	access.leadTo(serveChecks(t, other))
	if problem := access.ask(t.Context(), "http://music.example.com"); problem != problemOtherServer {
		t.Errorf("another Reedwing has the problem %q", problem)
	}
}

func TestAProxyMustNotHideItsVisitors(t *testing.T) {
	access := newAccess(t)
	mux := http.NewServeMux()
	mux.HandleFunc(CheckPattern, access.AnswerCheck)
	access.leadTo(answerWith(t, mux.ServeHTTP))
	if problem := access.ask(t.Context(), "http://music.example.com"); problem != problemHidden {
		t.Errorf("a proxy that hides visitors has the problem %q", problem)
	}
}

func TestTheCheckAnswersOnlyItsOwnQuestions(t *testing.T) {
	access := newAccess(t)
	server := serveChecks(t, access)
	for text, wanted := range map[string]int{
		strings.Repeat("a", 26): http.StatusOK,
		"short":                 http.StatusNotFound,
		strings.Repeat("a", 65): http.StatusNotFound,
	} {
		response, err := http.Get(server.URL + checkPath + text)
		must(t, err)
		response.Body.Close()
		if response.StatusCode != wanted || response.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%q gave %d with %v", text, response.StatusCode, response.Header)
		}
	}
}

func TestWhyAnAddressDoesNotWork(t *testing.T) {
	answer := func(status int, body string, headers map[string]string) http.HandlerFunc {
		return func(writer http.ResponseWriter, _ *http.Request) {
			for name, value := range headers {
				writer.Header().Set(name, value)
			}
			writer.WriteHeader(status)
			io.WriteString(writer, body)
		}
	}
	for name, test := range map[string]struct {
		answer http.HandlerFunc
		wanted problem
	}{
		"another website":     {answer(http.StatusOK, "<html>", nil), problemOtherServer},
		"no tunnel":           {answer(statusNoOrigin, "error code: 1033", nil), problemTunnelDown},
		"no origin":           {answer(statusNoOrigin, "origin unreachable", nil), problemNotRouted},
		"no route":            {answer(http.StatusNotFound, "", map[string]string{"Server": "cloudflare"}), problemNotRouted},
		"a proxy that fails":  {answer(http.StatusBadGateway, "", nil), problemProxy},
		"a different address": {answer(http.StatusMovedPermanently, "", map[string]string{"Location": "https://elsewhere.example.com/"}), problemRedirect},
	} {
		access := newAccess(t)
		access.leadTo(answerWith(t, test.answer))
		if problem := access.ask(t.Context(), "http://music.example.com"); problem != test.wanted {
			t.Errorf("%s has the problem %q, not %q", name, problem, test.wanted)
		}
	}
}

func TestWhyAnAddressDoesNotAnswer(t *testing.T) {
	fail := func(err error) func(context.Context, string, string) (net.Conn, error) {
		return func(context.Context, string, string) (net.Conn, error) { return nil, err }
	}
	access := newAccess(t)
	access.client.Transport = &http.Transport{DialContext: fail(&net.DNSError{Err: "no such host"})}
	if problem := access.ask(t.Context(), "https://music.example.com"); problem != problemDNS {
		t.Errorf("an unknown domain has the problem %q", problem)
	}
	access.client.Transport = &http.Transport{DialContext: fail(errors.New("connection refused"))}
	if problem := access.ask(t.Context(), "https://music.example.com"); problem != problemUnreachable {
		t.Errorf("a closed port has the problem %q", problem)
	}

	// Nobody trusts the test server's certificate.
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	server.Config.ErrorLog = nil
	access.leadTo(server)
	if problem := access.ask(t.Context(), "https://music.example.com"); problem != problemCertificate {
		t.Errorf("a wrong certificate has the problem %q", problem)
	}
}
