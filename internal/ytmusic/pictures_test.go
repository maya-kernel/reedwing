package ytmusic

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const still = "https://i.ytimg.com/vi/abcdefghijk/"

func TestPicturesAreAskedForInTheirBestSize(t *testing.T) {
	const picture, bestPicture = "https://yt3.googleusercontent.com/abc", "https://yt3.googleusercontent.com/abc=s1200-p-l90-rj"
	tests := map[string]string{
		picture + "=w120-h120-l90-rj":                              bestPicture,
		picture + "=w120-c-h120-k-c0x00ffffff-no-l90-rj":           bestPicture,
		picture + "=w2456-h1023-p-l90-rj":                          bestPicture,
		picture + "=s576":                                          bestPicture,
		"//yt3.ggpht.com/abc=s88-c-k-no":                           "https://yt3.ggpht.com/abc=s1200-p-l90-rj",
		picture:                                                    picture,
		still + "hq720.jpg?sqp=a&rs=b":                             still + "hq720.jpg",
		still + "hqdefault.jpg?sqp=a&rs=b":                         still + "hqdefault.jpg?sqp=a&rs=b",
		"https://i.ytimg.com/pl_c/PLabc/square.jpg?sqp=a&rs=b":     "https://i.ytimg.com/pl_c/PLabc/square.jpg?sqp=a&rs=b",
		"https://music.youtube.com/image/radioart?videos=a&size=9": "https://music.youtube.com/image/radioart?videos=a&size=9",
		"http://example.com/picture.jpg":                           "",
	}
	for address, want := range tests {
		part := node{map[string]any{"thumbnails": []any{map[string]any{"url": address}}}}
		if got := pictureFrom(part); got != want {
			t.Errorf("%s became %s", address, got)
		}
	}
}

func TestLargeStillsAreOnlyGivenWhenTheyExist(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/vi/abcdefghijk/hq720.jpg":
		case "/vi/brokenbroke/hq720.jpg":
			http.Error(writer, "", http.StatusInternalServerError)
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	client := At(server.URL)

	if got, err := client.LargeStill(t.Context(), still+"hqdefault.jpg"); err != nil || got != server.URL+"/vi/abcdefghijk/hq720.jpg" {
		t.Errorf("got %q, %v", got, err)
	}
	if got, err := client.LargeStill(t.Context(), "https://i.ytimg.com/vi/smallvideos/hqdefault.jpg"); err != nil || got != "" {
		t.Errorf("got %q, %v for a video without one", got, err)
	}
	if _, err := client.LargeStill(t.Context(), "https://i.ytimg.com/vi/brokenbroke/hqdefault.jpg"); err == nil {
		t.Error("a broken server counts as an answer")
	}
	if got, err := client.LargeStill(t.Context(), "https://example.com/cover.jpg"); err != nil || got != "" {
		t.Errorf("got %q, %v for a cover", got, err)
	}
}
