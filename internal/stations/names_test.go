package stations

import "testing"

func TestNamesAreTidied(t *testing.T) {
	for name, want := range map[string]string{
		" Example FM ":                    "Example FM",
		"evergreen-tamil-radio":           "Evergreen Tamil Radio",
		"friends tamil fm":                "Friends Tamil FM",
		"Example_Dance":                   "Example Dance",
		"Example Radio 2 (128k)":          "Example Radio 2",
		"Example 106.2 [AAC]":             "Example 106.2",
		"Example (London, UK) 48k aac+":   "Example (London, UK)",
		"Example - The best of the 1980s": "Example - The best of the 1980s",
		"Coast-FM":                        "Coast FM",
		"80s80s":                          "80s80s",
		"रेडियो":                          "रेडियो",
		"128k":                            "128k",
	} {
		if got := tidyName(name); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}

func TestOnlyACountryGivesALongList(t *testing.T) {
	entries := make([]entry, maxInCountry+1)
	for position := range entries {
		letters := string(rune('a'+position/26)) + string(rune('a'+position%26))
		entries[position] = entry{UUID: uuid, Name: letters, URL: "http://" + letters, Codec: "MP3"}
	}
	for _, limit := range []int{maxNamed, maxInCountry} {
		if found := stationsFrom(entries, limit); len(found) != limit {
			t.Errorf("got %d stations, want %d", len(found), limit)
		}
	}
}
