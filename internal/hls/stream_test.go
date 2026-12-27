package hls

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const testAgent = "test"

// A sound frame as a player sees it: the mark of its kind, then a name to tell it by.
func frame(name string) string {
	return "\xff\xf1" + name
}

func tag(text string) string {
	return "ID3\x04\x00\x00\x00\x00\x00" + string(rune(len(text))) + text
}

// station serves files by path and counts how often the playlist was asked for.
type station struct {
	files     map[string]string
	playlists []string
	asked     int
}

func (station *station) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if request.URL.Path == "/live/list.m3u8" {
		current := station.playlists[min(station.asked, len(station.playlists)-1)]
		station.asked++
		_, _ = io.WriteString(writer, current)
		return
	}
	content, isThere := station.files[request.URL.Path]
	if !isThere {
		http.NotFound(writer, request)
		return
	}
	_, _ = io.WriteString(writer, content)
}

func listOf(first int, names ...string) string {
	list := fmt.Sprintf("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n", first)
	for _, name := range names {
		list += "#EXTINF:10.0,\n" + name + "\n"
	}
	return list
}

func TestPiecesBecomeOneStream(t *testing.T) {
	radio := &station{
		files: map[string]string{
			"/top.m3u8": "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=900000,RESOLUTION=640x360\nvideo.m3u8\n" +
				"#EXT-X-STREAM-INF:BANDWIDTH=64000,CODECS=\"mp4a.40.5,x\"\nlow.m3u8\n" +
				"#EXT-X-STREAM-INF:BANDWIDTH=128000\nlive/list.m3u8\n",
			"/live/2": tag("t") + tag("title") + frame("two"), "/live/3": frame("three"), "/live/5": frame("five"),
		},
		playlists: []string{
			listOf(1, "1", "2", "3"),
			listOf(1, "1", "2"),
			// The fourth is lost.
			listOf(2, "2", "3", "4", "5") + "#EXT-X-ENDLIST\n",
		},
	}
	server := httptest.NewServer(radio)
	defer server.Close()

	stream, err := Open(t.Context(), http.DefaultClient, testAgent, server.URL+"/top.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	sound, err := io.ReadAll(stream)
	if want := frame("two") + frame("three") + frame("five"); err != nil || string(sound) != want {
		t.Errorf("got %q, %v; want %q", sound, err, want)
	}
	if stream.ContentType != aacType {
		t.Errorf("got %s", stream.ContentType)
	}
}

func TestAStationThatStartsOverIsFollowed(t *testing.T) {
	stream := &Stream{next: 900}
	stream.follow(playlist{pieces: []piece{{number: 0}, {number: 1}, {number: 2}}})
	if len(stream.waiting) == 0 {
		t.Error("nothing to play")
	}
	stream = &Stream{next: 4}
	stream.follow(playlist{pieces: []piece{{number: 0}, {number: 1}, {number: 2}}})
	if len(stream.waiting) != 0 {
		t.Error("an old copy of the list was played again")
	}
}

func TestWhatCannotBeJoinedIsRefused(t *testing.T) {
	for name, list := range map[string]string{
		"locked":          strings.Replace(listOf(1, "a"), "#EXTINF", "#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF", 1),
		"another format":  strings.Replace(listOf(1, "a"), "#EXTINF", "#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF", 1),
		"without a sound": listOf(1, "a", "b", "c", "d"),
		"no playlist":     "<html></html>",
	} {
		server := httptest.NewServer(&station{playlists: []string{list}})
		stream, err := Open(t.Context(), http.DefaultClient, testAgent, server.URL+"/live/list.m3u8")
		if err == nil {
			stream.Close()
			t.Errorf("%s was opened", name)
		}
		server.Close()
	}
}

func TestClosingEndsTheWait(t *testing.T) {
	server := httptest.NewServer(&station{
		files:     map[string]string{"/live/1": frame("one")},
		playlists: []string{strings.Replace(listOf(1, "1"), "DURATION:1\n", "DURATION:60\n", 1)},
	})
	defer server.Close()
	stream, err := Open(t.Context(), http.DefaultClient, testAgent, server.URL+"/live/list.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error)
	go func() {
		_, err := io.ReadAll(stream)
		ended <- err
	}()
	stream.Close()
	if err := <-ended; err == nil || errors.Is(err, errStopped) {
		t.Errorf("got %v", err)
	}
}

func TestOnlyWebAddressesAreAsked(t *testing.T) {
	base, _ := url.Parse("https://example.com/a/list.m3u8")
	list, err := parsePlaylist(listOf(7, "file:///etc/passwd", "../b.aac?x=1"), base)
	if err != nil || len(list.pieces) != 1 || list.pieces[0].address != "https://example.com/b.aac?x=1" || list.pieces[0].number != 8 {
		t.Errorf("got %+v, %v", list, err)
	}
}
