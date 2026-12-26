package skips

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const answer = `[
	{"videoID": "abcdefghijk", "segments": [
		{"segment": [200.5, 212]}, {"segment": [0, 30.25]}, {"segment": [25, 40]}, {"segment": [90, 90.4]}
	]},
	{"videoID": "another-one", "segments": [{"segment": [1, 100]}]}
]`

func TestOnlyThisVideosPartsAreJoined(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.Contains(request.URL.String(), "abcdefghijk") {
			t.Error("the video id was sent")
		}
		_, _ = writer.Write([]byte(answer))
	}))
	defer server.Close()

	skips, err := newClient(server.URL).Of(t.Context(), "abcdefghijk")
	want := []Skip{{0, 40_000}, {200_500, 212_000}}
	if err != nil || !slices.Equal(skips, want) {
		t.Errorf("got %v, %v", skips, err)
	}
}

func TestAnUnmarkedVideoHasNone(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()

	skips, err := newClient(server.URL).Of(t.Context(), "abcdefghijk")
	if err != nil || skips == nil || len(skips) != 0 {
		t.Errorf("got %v, %v", skips, err)
	}
}
