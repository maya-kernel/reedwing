package tidal

import (
	"testing"

	"github.com/maya-kernel/reedwing/internal/music"
)

func offer(id int64, title, version string, seconds int64, artists ...string) track {
	offered := track{
		ID: id, Title: title, Version: version, DurationSeconds: seconds,
		AllowStreaming: true, StreamReady: true, AudioQuality: losslessQuality,
	}
	for _, artist := range artists {
		offered.Artists = append(offered.Artists, struct {
			Name string `json:"name"`
		}{artist})
	}
	return offered
}

func TestOnlyTheSameRecordingIsPicked(t *testing.T) {
	cases := []struct {
		why     string
		title   string
		artists []string
		offered track
		isSame  bool
	}{
		{"the same", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky", "", 200, "The Example"), true},
		{"other letters", "BLUE SKY!", []string{"the example"}, offer(1, "Blue Sky", "", 201, "The Example"), true},
		{"a guest in the title", "Blue Sky (feat. A Guest)", []string{"The Example"}, offer(1, "Blue Sky", "", 200, "The Example", "A Guest"), true},
		{"a guest without brackets", "Blue Sky feat. A Guest", []string{"The Example"}, offer(1, "Blue Sky", "", 200, "The Example"), true},
		{"the film it is from", `Blue Sky (From "The Film")`, []string{"The Example"}, offer(1, "Blue Sky", "", 200, "The Example"), true},
		{"a remaster", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky", "Remastered 2011", 200, "The Example"), true},
		{"the album version", "Blue Sky - Album Version", []string{"The Example"}, offer(1, "Blue Sky", "", 200, "The Example"), true},
		{"only one singer in common", "Blue Sky", []string{"First Singer"}, offer(1, "Blue Sky", "", 200, "A Composer", "First Singer"), true},
		{"two names in one", "Blue Sky", []string{"First Singer & Second Singer"}, offer(1, "Blue Sky", "", 200, "Second Singer"), true},
		{"a name in brackets first", "(Under The) Blue Sky", []string{"The Example"}, offer(1, "(Under The) Blue Sky", "", 200, "The Example"), true},
		{"another script", "नीला आसमान", []string{"The Example"}, offer(1, "नीला आसमान", "", 200, "The Example"), true},
		{"both live", "Blue Sky (Live at The Hall)", []string{"The Example"}, offer(1, "Blue Sky", "Live at The Hall", 200, "The Example"), true},

		{"live", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky", "Live", 200, "The Example"), false},
		{"live elsewhere", "Blue Sky (Live at The Hall)", []string{"The Example"}, offer(1, "Blue Sky", "Live at The Park", 200, "The Example"), false},
		{"not live", "Blue Sky (Live)", []string{"The Example"}, offer(1, "Blue Sky", "", 200, "The Example"), false},
		{"a remix", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky (Somebody Remix)", "", 200, "The Example"), false},
		{"acoustic", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky", "Acoustic Version", 200, "The Example"), false},
		{"an edit", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky", "Radio Edit", 200, "The Example"), false},
		{"a new recording", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky (Example's Version)", "", 200, "The Example"), false},
		{"karaoke", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky (Karaoke)", "", 200, "The Example"), false},
		{"a cover", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky", "", 200, "Somebody Else"), false},
		{"another song", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky Again", "", 200, "The Example"), false},
		{"another part", "Blue Sky, Pt. 1", []string{"The Example"}, offer(1, "Blue Sky, Pt. 2", "", 200, "The Example"), false},
		{"longer", "Blue Sky", []string{"The Example"}, offer(1, "Blue Sky", "", 204, "The Example"), false},
	}
	for _, example := range cases {
		t.Run(example.why, func(t *testing.T) {
			song := music.Song{Title: example.title, Artists: example.artists, DurationMs: 200_000}
			if _, isSame := pick(song, []track{example.offered}); isSame != example.isSame {
				t.Errorf("got %v", isSame)
			}
		})
	}
}

func TestTheClosestTrackIsPicked(t *testing.T) {
	song := music.Song{Title: "Blue Sky", Artists: []string{"The Example"}, Album: "The Album", DurationMs: 200_000}
	fromAlbum := offer(3, "Blue Sky", "", 200, "The Example")
	fromAlbum.Album.Title = "The Album"
	found, isFound := pick(song, []track{
		offer(1, "Blue Sky", "", 202, "The Example"), offer(2, "Blue Sky", "", 200, "The Example"), fromAlbum,
	})
	if !isFound || found.ID != 3 {
		t.Errorf("got %d", found.ID)
	}
}

func TestSomeSongsHaveNoTrack(t *testing.T) {
	song := music.Song{Title: "Blue Sky", Artists: []string{"The Example"}, DurationMs: 200_000}
	video, withoutLength, explicit := song, song, song
	video.IsVideo, withoutLength.DurationMs, explicit.IsExplicit = true, 0, true
	for name, song := range map[string]music.Song{"a video": video, "no length": withoutLength, "an explicit one": explicit} {
		if _, isFound := pick(song, []track{offer(1, "Blue Sky", "", 200, "The Example")}); isFound {
			t.Errorf("%s got a track", name)
		}
	}

	notReady := offer(1, "Blue Sky", "", 200, "The Example")
	notReady.StreamReady = false
	if _, isFound := pick(song, []track{notReady}); isFound {
		t.Error("a track that isn't ready was picked")
	}
}

func TestSearchText(t *testing.T) {
	song := music.Song{Title: `Blue Sky (From "The Film") - Live`, Artists: []string{"The Example", "A Guest"}}
	if text := searchText(song); text != "The Example Blue Sky" {
		t.Errorf("got %q", text)
	}
}
