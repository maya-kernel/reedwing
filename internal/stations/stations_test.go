package stations

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

const (
	uuid = "960cf833-0601-11e8-ae97-52543be04c81"
	list = `[
		{"stationuuid": "` + uuid + `", "name": " Example FM ", "url_resolved": "http://a", "codec": "MP3", "hls": 0,
		 "favicon": "https://example.com/logo.png", "countrycode": "IN", "language": "hindi,english", "tags": "pop,hits,,news,talk"},
		{"stationuuid": "` + uuid + `", "name": "The same again", "url_resolved": "http://a", "codec": "MP3", "hls": 0},
		{"stationuuid": "` + uuid + `", "name": "example fm (128k)", "url_resolved": "http://e", "codec": "MP3", "hls": 0},
		{"stationuuid": "` + uuid + `", "name": "In pieces", "url_resolved": "http://b", "codec": "AAC,H.264", "hls": 1},
		{"stationuuid": "` + uuid + `", "name": "Another format", "url_resolved": "http://c", "codec": "FLAC", "hls": 0},
		{"stationuuid": "../url", "name": "Not an id", "url_resolved": "http://d", "codec": "MP3", "hls": 0}
	]`
)

func TestOnlyPlayableStationsAreListed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.FormValue("countrycode") != "IN" {
			t.Errorf("asked %s", request.URL)
		}
		_, _ = writer.Write([]byte(list))
	}))
	defer server.Close()

	stations, err := newClient(server.URL, http.DefaultClient).Find(t.Context(), "", "IN")
	if err != nil || len(stations) != 2 || stations[1].Name != "In pieces" {
		t.Fatalf("got %+v, %v", stations, err)
	}
	station := stations[0]
	if station.ID != "st-"+uuid || station.Name != "Example FM" || len(station.Tags) != 4 || len(station.Languages) != 2 || station.ArtworkURL == "" {
		t.Errorf("got %+v", station)
	}
}

func TestOpenPassesOnTheBroadcast(t *testing.T) {
	radio := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "audio/aacp; charset=x")
		_, _ = writer.Write([]byte("music"))
	}))
	defer radio.Close()
	directory := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{"ok": true, "url": "` + radio.URL + `"}`))
	}))
	defer directory.Close()

	broadcast, err := newClient(directory.URL, http.DefaultClient).Open(t.Context(), uuid)
	if err != nil {
		t.Fatal(err)
	}
	defer broadcast.Close()
	if content, _ := io.ReadAll(broadcast); string(content) != "music" || broadcast.ContentType != "audio/aac" {
		t.Errorf("got %q as %s", content, broadcast.ContentType)
	}

	if _, err := newClient(directory.URL, publicOnly()).Open(t.Context(), uuid); err == nil {
		t.Error("an address on this computer was opened")
	}
}

func TestHomeAddressesAreRefused(t *testing.T) {
	for address, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.0.0.8": false, "192.168.1.4": false, "169.254.169.254": false,
		"100.64.1.1": false, "0.0.0.0": false, "::1": false, "fe80::1": false, "fd00::1": false,
	} {
		if isPublic(netip.MustParseAddr(address)) != want {
			t.Errorf("%s: want %t", address, want)
		}
	}
}

func TestIDs(t *testing.T) {
	if found, isStation := UUIDFromID("st-" + uuid); !isStation || found != uuid {
		t.Errorf("got %q", found)
	}
	for _, id := range []string{uuid, "st-", "st-../json", "yt-abcdefghijk"} {
		if _, isStation := UUIDFromID(id); isStation {
			t.Errorf("%q was accepted", id)
		}
	}
}
