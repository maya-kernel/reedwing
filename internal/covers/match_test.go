package covers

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
		"an hour of it":      {music.Song{Title: "Kesariya", Artists: []string{"Pritam"}, DurationMs: 60 * minuteMs}, false},
		"somebody else":      {music.Song{Title: "Kesariya", Artists: []string{"Geeta Rabari"}}, false},
		"another song":       {music.Song{Title: "Kesariya Kyari", Artists: []string{"Arijit Singh"}}, false},
		"live":               {music.Song{Title: "Arijit Singh - Kesariya (Live)", Artists: []string{"A Channel"}}, false},
		"dance":              {music.Song{Title: "Kesariya | Dance Cover | Arijit Singh", Artists: []string{"A Studio"}}, false},
		"no title":           {music.Song{Title: "???", Artists: []string{"Pritam"}}, false},
	}
	for name, test := range tests {
		if got := describe(test.video).holds(describe(song)); got != test.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestTitlesMadeOfFillersStillMatch(t *testing.T) {
	song := music.Song{Title: "Music", Artists: []string{"Madonna"}}
	if !describe(song).holds(describe(song)) {
		t.Error("the song doesn't match itself")
	}
}

func TestShortNamesMustBeWholeNames(t *testing.T) {
	song := describe(music.Song{Title: "Stay", Artists: []string{"SR"}})
	if !describe(music.Song{Title: "Stay", Artists: []string{"SR"}}).holds(song) {
		t.Error("the artist's own video doesn't match")
	}
	if describe(music.Song{Title: "Stay", Artists: []string{"Israel"}}).holds(song) {
		t.Error("a short name matched inside another")
	}
}

func TestTheClosestLengthWins(t *testing.T) {
	const secondMs = 1000
	songs := describeAll([]music.Song{
		{Title: "Example Melody Again", Artists: []string{"Singer"}, DurationMs: 296 * secondMs, ArtworkURL: "older"},
		{Title: `Example Melody (From "Film")`, Artists: []string{"Singer"}, DurationMs: 226 * secondMs, ArtworkURL: "film"},
	})
	for lengthMs, want := range map[int64]string{230 * secondMs: "film", 300 * secondMs: "older", 0: "older"} {
		video := music.Song{Title: "Example Melody Again", Artists: []string{"Singer"}, DurationMs: lengthMs}
		if got := coverAmong(songs, video); got != want {
			t.Errorf("%d ms: got %q", lengthMs, got)
		}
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
	if got := searchText(video); got != "kesariya brahmastra Arijit Singh" {
		t.Errorf("got %q", got)
	}
	if got := searchText(music.Song{Title: "Official Video", Artists: []string{"Somebody"}}); got != "official video Somebody" {
		t.Errorf("got %q", got)
	}
}
