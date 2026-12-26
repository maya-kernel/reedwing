package videos

import (
	"testing"

	"github.com/maya-kernel/reedwing/internal/music"
)

const minuteMs = 60_000

func TestVideosFindTheirSong(t *testing.T) {
	song := music.Song{Title: `Kesariya (From "Brahmastra")`, Artists: []string{"Pritam", "Arijit Singh"}, DurationMs: 4 * minuteMs}
	tests := map[string]struct {
		video music.Song
		want  bool
	}{
		"official video":     {music.Song{Title: "Kesariya (Official Video)", Artists: []string{"Arijit Singh"}}, true},
		"named by a channel": {music.Song{Title: "Arijit Singh: Kesariya (Lyrics) | Brahmastra", Artists: []string{"A Channel"}}, true},
		"longer opening":     {music.Song{Title: "Kesariya", Artists: []string{"Pritam"}, DurationMs: 5 * minuteMs}, true},
		"cut to half":        {music.Song{Title: "Kesariya", Artists: []string{"Pritam"}, DurationMs: 2 * minuteMs}, true},
		"a short clip":       {music.Song{Title: "Kesariya", Artists: []string{"Pritam"}, DurationMs: minuteMs}, false},
		"a duet":             {music.Song{Title: "Kesariya (Duet)", Artists: []string{"Arijit Singh"}}, false},
		"an hour of it":      {music.Song{Title: "Kesariya", Artists: []string{"Pritam"}, DurationMs: 60 * minuteMs}, false},
		"somebody else":      {music.Song{Title: "Kesariya", Artists: []string{"Geeta Rabari"}}, false},
		"another song":       {music.Song{Title: "Kesariya Kyari", Artists: []string{"Arijit Singh"}}, false},
		"live":               {music.Song{Title: "Arijit Singh - Kesariya (Live)", Artists: []string{"A Channel"}}, false},
		"dance":              {music.Song{Title: "Kesariya | Dance Cover | Arijit Singh", Artists: []string{"A Studio"}}, false},
		"no title":           {music.Song{Title: "???", Artists: []string{"Pritam"}}, false},
	}
	for name, test := range tests {
		if got := Describe(test.video).Holds(Describe(song)); got != test.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestTitlesMadeOfFillersStillMatch(t *testing.T) {
	song := music.Song{Title: "Music", Artists: []string{"Madonna"}}
	if !Describe(song).Holds(Describe(song)) {
		t.Error("the song doesn't match itself")
	}
}

func TestShortNamesMustBeWholeNames(t *testing.T) {
	song := Describe(music.Song{Title: "Stay", Artists: []string{"SR"}})
	if !Describe(music.Song{Title: "Stay", Artists: []string{"SR"}}).Holds(song) {
		t.Error("the artist's own video doesn't match")
	}
	if Describe(music.Song{Title: "Stay", Artists: []string{"Israel"}}).Holds(song) {
		t.Error("a short name matched inside another")
	}
}

func TestNamesThatNearlyFit(t *testing.T) {
	tests := map[string]struct {
		one, other string
		want       bool
	}{
		"goes on":            {"examplesong", "examplesongagain", true},
		"a short start":      {"example", "examplesong", false},
		"a number":           {"examplesong", "examplesong2", false},
		"short, two scripts": {"धनियाहमार", "dhaniyahamar", true},
		"another short name": {"धनियाहमार", "dilhamara", false},
	}
	for name, test := range tests {
		if nearlyFits(test.one, test.other) != test.want || nearlyFits(test.other, test.one) != test.want {
			t.Errorf("%s: wanted %v", name, test.want)
		}
	}
}

func TestSearchTextLeavesOutWhatIsNotTheSong(t *testing.T) {
	video := music.Song{Title: "Kesariya (Official Video) | Brahmastra | Ranbir Kapoor | A Label", Artists: []string{"Arijit Singh", "Pritam"}}
	if got := SearchText(video); got != "kesariya brahmastra Arijit Singh" {
		t.Errorf("got %q", got)
	}
	if got := SearchText(music.Song{Title: "Official Video", Artists: []string{"Somebody"}}); got != "official video Somebody" {
		t.Errorf("got %q", got)
	}
}
