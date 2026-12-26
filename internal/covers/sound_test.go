package covers

import (
	"testing"

	"github.com/maya-kernel/reedwing/internal/music"
)

func TestNamesThatSoundLikeEachOther(t *testing.T) {
	for one, other := range map[string]string{
		"हमारानयागाना":   "hamaranayagaana",
		"सड़ककिनारेघर":   "sadakkinareghar",
		"mohabbatkegeet": "mohhabatkegeet",
		"chadarkerang":   "chaadarkeyrang",
		"আমারপ্রথমগান":   "amarprothomgaan",
		"నాకొత్తపాటలు":   "naakothapaatalu",
		"सड़ककिनारेघरs":  "sadakkinareghar",
		"नयागानादिलसे२":  "nayagaanadilse2",
	} {
		if !soundsLike(one, other) || !soundsLike(other, one) {
			t.Errorf("%s (%s) and %s (%s) differ", one, string(soundOf(one)), other, string(soundOf(other)))
		}
	}
}

func TestNamesThatSoundDifferent(t *testing.T) {
	for one, other := range map[string]string{
		"हमारानयागाना": "tumharapuranageet",
		"dilkarta":     "dilkarda",
		"aaja":         "aaj",
		"夜のうた":         "朝のうた",
		"mylongersong": "mylongersongagain",
		"thelongsong":  "thelongsong2",
		"मेरादिलकागाना": "meradilkagaana2",
	} {
		if soundsLike(one, other) || soundsLike(other, one) {
			t.Errorf("%s (%s) and %s (%s) are the same", one, string(soundOf(one)), other, string(soundOf(other)))
		}
	}
}

func TestOneLetterApart(t *testing.T) {
	for _, test := range []struct {
		one, other string
		want       bool
	}{
		{"abcd", "abxd", true}, {"abcd", "abd", true}, {"abcd", "abcde", true}, {"abcd", "xabcd", true},
		{"abcd", "abcd", true}, {"abcd", "abcd2", false}, {"ab1", "ab2", false}, {"abcd", "abxy", false}, {"abcd", "ab", false}, {"abcd", "bacd", false},
	} {
		if isOneLetterApart([]rune(test.one), []rune(test.other)) != test.want {
			t.Errorf("%s and %s: want %v", test.one, test.other, test.want)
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
