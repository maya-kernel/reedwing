package outside

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	tunnelOne = "6ff42ae2-765d-4adf-8112-31c55c1551ef"
	tunnelTwo = "0b9c3f51-1c1b-4a7e-9d0e-2f5f6f1f7a10"
	badSecret = "a refused secret"
)

// TestMain lets this test program stand in for cloudflared when it is started as one.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "tunnel" {
		actAsCloudflared()
		return
	}
	os.Exit(m.Run())
}

func actAsCloudflared() {
	token, _ := base64.StdEncoding.DecodeString(os.Getenv("TUNNEL_TOKEN"))
	if strings.Contains(string(token), badSecret) {
		fmt.Fprintln(os.Stderr, `2026-12-27T00:00:00Z ERR Couldn't start tunnel error="Unauthorized: Invalid tunnel secret"`)
		os.Exit(1)
	}
	for position, argument := range os.Args {
		if argument == "--metrics" {
			http.ListenAndServe(os.Args[position+1], http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		}
	}
}

func tokenFor(tunnel, secret string) string {
	content := fmt.Sprintf(`{"a":"0123456789abcdef0123456789abcdef","t":%q,"s":%q}`, tunnel, secret)
	return base64.StdEncoding.EncodeToString([]byte(content))
}

func openAccess(t *testing.T, path string) *Access {
	t.Helper()
	access, err := Open(Options{Path: path, Port: "26800", Program: os.Args[0]})
	if err != nil {
		t.Fatal(err)
	}
	access.tunnel.askEvery = 10 * time.Millisecond
	access.tunnel.firstWait = 10 * time.Millisecond
	return access
}

func newAccess(t *testing.T) *Access {
	t.Helper()
	access := openAccess(t, filepath.Join(t.TempDir(), "outside.json"))
	t.Cleanup(access.tunnel.stop)
	return access
}

// leadTo makes every address on the internet lead to one server.
func (access *Access) leadTo(server *httptest.Server) {
	access.client.Transport = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
}

func answerWith(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

// serveChecks answers like a proxy in front of Reedwing.
func serveChecks(t *testing.T, access *Access) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc(CheckPattern, access.AnswerCheck)
	return answerWith(t, func(writer http.ResponseWriter, request *http.Request) {
		request.Header.Set("X-Forwarded-For", "203.0.113.7")
		mux.ServeHTTP(writer, request)
	})
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, access *Access, wanted Connection) Status {
	t.Helper()
	for range 500 {
		if status := access.State().Tunnel.Status; status.Connection == wanted {
			return status
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the tunnel is %+v, not %s", access.State().Tunnel, wanted)
	return Status{}
}
