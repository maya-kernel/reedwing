package lavalink

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLoginRequests(t *testing.T) {
	var body string
	fake := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/youtube" || request.Header.Get("Authorization") != "password" {
			t.Errorf("got %s %s", request.Method, request.URL)
		}
		content, _ := io.ReadAll(request.Body)
		body = string(content)
		writer.WriteHeader(http.StatusNoContent)
	}))
	defer fake.Close()
	client := New(fake.URL, "password")

	for want, send := range map[string]func() error{
		`{"refreshToken":null,"skipInitialization":false}`:   func() error { return client.StartLogin(t.Context()) },
		`{"refreshToken":null,"skipInitialization":true}`:    func() error { return client.UseLoginToken(t.Context(), "") },
		`{"refreshToken":"token","skipInitialization":true}`: func() error { return client.UseLoginToken(t.Context(), "token") },
	} {
		if err := send(); err != nil || body != want {
			t.Errorf("sent %s, %v", body, err)
		}
	}
}

func TestLoginToken(t *testing.T) {
	for reply, want := range map[string]string{`{"refreshToken":"token"}`: "token", `{"refreshToken":null}`: ""} {
		if token, err := newClient(t, http.StatusOK, reply).LoginToken(t.Context()); err != nil || token != want {
			t.Errorf("%s gave %q, %v", reply, token, err)
		}
	}
	if err := newClient(t, http.StatusInternalServerError, "").UseLoginToken(t.Context(), "token"); err == nil {
		t.Error("a refused token looked fine")
	}
}

func TestSearchesStayOnOneLine(t *testing.T) {
	var query url.Values
	fake := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		query = request.URL.Query()
		io.WriteString(writer, `{"loadType":"empty","data":{}}`)
	}))
	defer fake.Close()

	if _, err := New(fake.URL, "password").Search(t.Context(), YouTube, "Singer\nSong\r\u0085end"); err != nil {
		t.Fatal(err)
	}
	if text := query.Get("identifier"); strings.ContainsAny(text, "\n\r\u0085") || !strings.HasPrefix(text, "ytsearch:Singer Song") {
		t.Fatalf("searched for %q", text)
	}
}
