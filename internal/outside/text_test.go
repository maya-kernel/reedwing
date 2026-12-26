package outside

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFindToken(t *testing.T) {
	token := tokenFor(tunnelOne, "a secret")
	for _, pasted := range []string{
		token,
		"  sudo cloudflared service install " + token + "\n",
		"docker run cloudflare/cloudflared:latest tunnel --no-autoupdate run --token " + token,
	} {
		if found := findToken(pasted); found == nil || found.Text != token || found.ID != tunnelOne {
			t.Errorf("found %+v", found)
		}
	}
	for _, pasted := range []string{
		"", "hello", tokenFor("not-a-tunnel", "a secret"), tokenFor(tunnelOne, ""),
		"eyJhbGciOiJIUzI1NiJ9.not-a-tunnel-token-at-all-just-something-else",
	} {
		if found := findToken(pasted); found != nil {
			t.Errorf("%q has the token %+v", pasted, found)
		}
	}
}

func TestTunnelErrorsInWords(t *testing.T) {
	for line, wanted := range map[string]string{
		`ERR Unauthorized: Invalid tunnel secret`:                                             "refused this token",
		`ERR Register tunnel error from server side error="Failed to get tunnel" connIndex=0`: "refused this token",
		`ERR dial tcp: lookup region1.v2.argotunnel.com: no such host`:                        "can't reach Cloudflare",
		`ERR Failed to dial a quic connection error="timeout"`:                                "can't reach Cloudflare",
		`FTL something new`:                                  "stopped unexpectedly",
		`INF Registered tunnel connection`:                   "",
		strings.Repeat("x", 100) + "\nERR Unauthorized\nINF": "refused this token",
	} {
		log := &errorLog{}
		log.read(strings.NewReader(line))
		if problem := log.problem(); (wanted == "") != (problem == "") || !strings.Contains(problem, wanted) {
			t.Errorf("%q became %q", line, problem)
		}
	}
}

func TestIsFromHome(t *testing.T) {
	for host, wanted := range map[string]bool{
		"localhost:26800": true, "127.0.0.1:26800": true, "[::1]:26800": true, "192.168.1.20:26800": true,
		"10.0.0.5": true, "100.101.102.103:26800": true, "[fd12::1]:26800": true, "living-room-pc:26800": true, "pc.local": true,
		"music.example.com": false, "MUSIC.example.com:443": false, "203.0.113.7:26800": false, "[2001:db8::1]": false,
		"localhost.example.com": false, "192.168.1.20.example.com": false, "": false,
	} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Host = host
		if IsFromHome(request) != wanted {
			t.Errorf("%q is from home: %v", host, !wanted)
		}
	}
	for _, header := range proxyHeaders {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Host = "localhost:26800"
		request.Header.Set(header, "203.0.113.7")
		if IsFromHome(request) {
			t.Errorf("a request with %s counts as from home", header)
		}
	}
}
