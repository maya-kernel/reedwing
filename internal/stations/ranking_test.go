package stations

import "testing"

func TestBroadcastersComeBeforeRentedStreams(t *testing.T) {
	entries := []entry{
		{Name: "One Singer Radio", URL: "https://stream.zeno.fm/a", Clicks: 2000},
		{Name: "My Hits", URL: "http://music.example.com:8010/radio.mp3", Clicks: 1900},
		{Name: "World News HD (720P)", URL: "https://tv.example.com/a.m3u8", IsHLS: 1, Clicks: 9000},
		{Name: "National Service", URL: "https://live.example.com/a.m3u8", IsHLS: 1, Clicks: 600},
		{Name: "City 98.3 FM", URL: "https://city.example.com/live", Clicks: 300},
		{Name: "Culture", URL: "https://culture.example.com/live", Tags: "talk,Public Radio", Clicks: 310},
		{Name: "Web Hits", URL: "https://web.example.com/live", Clicks: 500},
	}
	want := []string{"National Service", "City 98.3 FM", "Culture", "Web Hits", "My Hits", "One Singer Radio"}

	ranked := rank(entries)
	if len(ranked) != len(want) {
		t.Fatalf("got %+v", ranked)
	}
	for index, name := range want {
		if ranked[index].Name != name {
			t.Errorf("place %d: got %q, want %q", index+1, ranked[index].Name, name)
		}
	}
}

func TestFrequencies(t *testing.T) {
	for name, want := range map[string]bool{
		"Radio Mirchi 98.3 Chennai": true, "93.5 jamshedpur": true, "Rock 89,1 FM": true, "Lyca 1458 AM": true,
		"Radio 24": false, "80s80s Radio": false, "Hits 2000s": false, "Mix 128.5": false, "5 AM Club": false,
	} {
		if frequencyPattern.MatchString(name) != want {
			t.Errorf("%q: want %t", name, want)
		}
	}
}

func TestOneNamePerStation(t *testing.T) {
	for left, right := range map[string]string{
		"BBC Radio 2 (128k)": "BBC Radio 2", "FIP - HLS": "fip", "Groove 320 kbps AAC": "Groove",
	} {
		if nameKey(left) != nameKey(right) {
			t.Errorf("%q and %q differ", left, right)
		}
	}
	for left, right := range map[string]string{"Radio 1": "Radio 2", "न्यूज़": "रेडियो", "128k": "320k"} {
		if nameKey(left) == nameKey(right) {
			t.Errorf("%q and %q are the same", left, right)
		}
	}
}
