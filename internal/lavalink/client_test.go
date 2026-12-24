package lavalink

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newClient(t *testing.T, status int, body string) *Client {
	t.Helper()
	fake := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "password" {
			t.Error("the password is missing")
		}
		writer.WriteHeader(status)
		io.WriteString(writer, body)
	}))
	t.Cleanup(fake.Close)
	return New(fake.URL, "password")
}

func TestSearchKeepsOnlyVideos(t *testing.T) {
	client := newClient(t, http.StatusOK, `{"loadType":"search","data":[
		{"info":{"identifier":"abcdefghijk","title":"Song","author":"Singer","length":1000}},
		{"info":{"identifier":"livestream0","title":"Radio","isStream":true}},
		{"info":{"identifier":"not a video","title":"Other"}}]}`)

	found, err := client.Search(t.Context(), YouTubeMusic, "Singer Song")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].ID != "yt-abcdefghijk" || found[0].DurationMs != 1000 {
		t.Fatalf("got %+v", found)
	}
}

func TestSearchTellsNothingFoundFromFailure(t *testing.T) {
	if found, err := newClient(t, http.StatusOK, `{"loadType":"empty","data":{}}`).Search(t.Context(), YouTube, "x"); err != nil || len(found) != 0 {
		t.Errorf("nothing found: got %v, %v", found, err)
	}
	if _, err := newClient(t, http.StatusOK, `{"loadType":"error","data":{}}`).Search(t.Context(), YouTube, "x"); err == nil {
		t.Error("a failed search looked fine")
	}
	if _, err := newClient(t, http.StatusInternalServerError, "").Search(t.Context(), YouTube, "x"); err == nil {
		t.Error("a broken server looked fine")
	}
}
