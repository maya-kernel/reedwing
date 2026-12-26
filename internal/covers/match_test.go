package covers

import (
	"testing"

	"github.com/maya-kernel/reedwing/internal/music"
)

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

func TestACoverFromATitleInAnotherScript(t *testing.T) {
	video := music.Song{Title: "Video | हमारा नया गाना | New Song", Artists: []string{"Example Singer"}, DurationMs: 186_000}
	song := music.Song{
		Title: "Hamara Naya Gaana", Artists: []string{"Example Singer"}, DurationMs: 177_000, ArtworkURL: "https://example.com/cover",
	}
	if cover := coverAmong(describeAll([]music.Song{song}), video); cover != song.ArtworkURL {
		t.Fatalf("got %q", cover)
	}

	song.Artists = []string{"Another Singer"}
	if cover := coverAmong(describeAll([]music.Song{song}), video); cover != "" {
		t.Fatal("took the cover of another singer")
	}
}
