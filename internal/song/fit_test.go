package song

import "testing"

func TestFits(t *testing.T) {
	query := Query{Title: "Husn", Artists: []string{"Anuv Jain"}, DurationMs: 218_000}
	for name, test := range map[string]struct {
		title      string
		artist     string
		durationMs int64
		want       bool
	}{
		"the song":                 {"Husn", "Anuv Jain", 217_000, true},
		"a video":                  {"Anuv Jain - HUSN (Official Video)", "Some Channel", 221_000, true},
		"an unknown length":        {"Husn", "Anuv Jain", 0, true},
		"a slowed version":         {"Husn", "Anuv Jain", 269_000, false},
		"the same title elsewhere": {"Husn", "Somebody", 218_000, false},
		"another song":             {"Gul", "Anuv Jain", 218_000, false},
		"nothing":                  {"", "", 0, false},
	} {
		if query.Fits(test.title, []string{test.artist}, test.durationMs) != test.want {
			t.Errorf("%s: want %t", name, test.want)
		}
	}
}

func TestAddressFromID(t *testing.T) {
	for id, want := range map[string]Address{
		"yt-abcdefghijk": {YouTube, "abcdefghijk"},
		"sc-1920323390":  {SoundCloud, "1920323390"},
	} {
		if address, isValid := AddressFromID(id); !isValid || address != want {
			t.Errorf("%q: got %+v", id, address)
		}
	}
	for _, id := range []string{"", "abcdefghijk", "yt-short", "sc-", "sc-12/34", "sc--1", "st-1"} {
		if _, isValid := AddressFromID(id); isValid {
			t.Errorf("%q was accepted", id)
		}
	}
}
