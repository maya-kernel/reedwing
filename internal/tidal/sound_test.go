package tidal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func box(name string, contents ...[]byte) []byte {
	content := slices.Concat(contents...)
	return slices.Concat(binary.BigEndian.AppendUint32(nil, uint32(len(content)+8)), []byte(name), content)
}

// streamInfo is what a FLAC file says about itself. Reedwing only passes it on.
var streamInfo = append([]byte{0x80, 0, 0, 34}, bytes.Repeat([]byte{7}, 34)...)

func startOfSong(sampleName string) []byte {
	sample := box(sampleName, make([]byte, 28), box("dfLa", make([]byte, 4), streamInfo))
	list := box("stsd", make([]byte, 8), sample)
	track := box("trak", box("mdia", box("minf", box("stbl", list))))
	return append(box("ftyp", []byte("iso5")), box("moov", track)...)
}

func fragmentOf(sound string, headerBytes int) []byte {
	return append(box("moof", make([]byte, headerBytes)), box("mdat", []byte(sound))...)
}

// serve gives out the start of a song and its pieces, and counts the questions.
func serve(t *testing.T, start []byte, pieces ...[]byte) manifest {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		content := start
		var number int
		if _, err := fmt.Sscanf(request.URL.Path, "/piece/%d", &number); err == nil {
			content = pieces[number]
		}
		if content == nil {
			http.Error(writer, "gone", http.StatusForbidden)
			return
		}
		http.ServeContent(writer, request, "", time.Time{}, bytes.NewReader(content))
	}))
	t.Cleanup(server.Close)

	song := manifest{start: server.URL + "/start"}
	for number := range pieces {
		song.pieces = append(song.pieces, fmt.Sprintf("%s/piece/%d", server.URL, number))
	}
	return song
}

func TestPiecesBecomeOneFile(t *testing.T) {
	var pieces [][]byte
	expected := append([]byte("fLaC"), streamInfo...)
	for number := range 30 {
		sound := strings.Repeat(string(rune('a'+number%26)), 100+number)
		pieces = append(pieces, fragmentOf(sound, 40+number%3))
		expected = append(expected, sound...)
	}

	song, size, err := openSound(t.Context(), http.DefaultClient, serve(t, startOfSong("fLaC"), pieces...))
	if err != nil {
		t.Fatal(err)
	}
	defer song.Close()
	content, err := io.ReadAll(song)
	if err != nil || !bytes.Equal(content, expected) {
		t.Errorf("read %d of %d bytes, %v", len(content), len(expected), err)
	}
	if size != int64(len(expected)) {
		t.Errorf("the size was said to be %d instead of %d", size, len(expected))
	}
}

func TestSongsThatCannotBeJoined(t *testing.T) {
	good := fragmentOf("sound", 40)
	for name, song := range map[string]manifest{
		"protected":       serve(t, startOfSong("enca"), good),
		"a missing piece": serve(t, startOfSong("fLaC"), good, nil),
		"another file":    serve(t, startOfSong("fLaC"), []byte("something else entirely")),
	} {
		if opened, _, err := openSound(t.Context(), http.DefaultClient, song); err == nil {
			opened.Close()
			t.Errorf("%s: it was opened", name)
		}
	}
}

func TestErrorsHideTheAddress(t *testing.T) {
	_, _, err := openSound(t.Context(), http.DefaultClient, manifest{start: "http://127.0.0.1:1/secret", pieces: nil})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("got %v", err)
	}
}

func TestClosingStopsTheSong(t *testing.T) {
	pieces := slices.Repeat([][]byte{fragmentOf("sound", 40)}, 20)
	song, _, err := openSound(t.Context(), http.DefaultClient, serve(t, startOfSong("fLaC"), pieces...))
	if err != nil {
		t.Fatal(err)
	}
	if err := song.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(song); err == nil {
		t.Error("a closed song ended as if it were whole")
	}
}

const goodManifest = `<?xml version='1.0' encoding='UTF-8'?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011"><Period id="0"><AdaptationSet id="0" contentType="audio">
<Representation id="0" codecs="flac" bandwidth="1018194" audioSamplingRate="44100">
<SegmentTemplate timescale="44100" initialization="https://a.audio.tidal.com/start?token=1"
 media="https://a.audio.tidal.com/$Number$.mp4?token=1" startNumber="1">
<SegmentTimeline><S d="176128" r="2"/><S d="70380"/></SegmentTimeline>
</SegmentTemplate></Representation></AdaptationSet></Period></MPD>`

func TestManifest(t *testing.T) {
	song, err := readManifest([]byte(goodManifest))
	if err != nil {
		t.Fatal(err)
	}
	if song.start != "https://a.audio.tidal.com/start?token=1" || len(song.pieces) != 4 ||
		song.pieces[3] != "https://a.audio.tidal.com/4.mp4?token=1" {
		t.Errorf("got %+v", song)
	}
}

func TestManifestsThatAreRefused(t *testing.T) {
	for name, change := range map[string][2]string{
		"protected":        {`<Representation`, `<ContentProtection/><Representation`},
		"another codec":    {`codecs="flac"`, `codecs="mp4a.40.2"`},
		"another server":   {`https://a.audio.tidal.com/start`, `https://example.com/start`},
		"a similar server": {`https://a.audio.tidal.com/$`, `https://a.audiotidal.com/$`},
		"not private":      {`media="https:`, `media="http:`},
		"a port":           {`a.audio.tidal.com/start`, `a.audio.tidal.com:8000/start`},
		"no numbers":       {`$Number$`, `1`},
		"too many pieces":  {`r="2"`, `r="999999999"`},
		"fewer than none":  {`r="2"`, `r="-5"`},
		"no pieces":        {`<S d="176128" r="2"/><S d="70380"/>`, ``},
		"not a list":       {`<MPD`, `<`},
	} {
		if _, err := readManifest([]byte(strings.Replace(goodManifest, change[0], change[1], 1))); !errors.Is(err, errManifest) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
