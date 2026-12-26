package listed

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/maya-kernel/reedwing/internal/music"
)

var errUnknown = errors.New("nobody knows this video")

type fakeSource map[string]music.Song

func (source fakeSource) Song(_ context.Context, videoID string) (music.Song, error) {
	found, isThere := source[videoID]
	if !isThere {
		return music.Song{}, errUnknown
	}
	return found, nil
}

func open(t *testing.T, path string) *Songs {
	t.Helper()
	songs, err := Open(fakeSource{"ddddddddddd": {Title: "From the source"}}, path)
	if err != nil {
		t.Fatal(err)
	}
	return songs
}

func shown(id string) music.Song {
	return music.Song{
		ID: id, Title: "Blue Sky", Artists: []string{"The Example"}, DurationMs: 200_000, IsVideo: true,
		ArtworkURL: "https://example.com/cover",
	}
}

func TestAListedSongIsKnownAfterARestartToo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "songs.json")
	before := open(t, path)
	before.Remember([]music.Song{shown("yt-aaaaaaaaaaa")})
	stopped, stop := context.WithCancel(t.Context())
	stop()
	before.Run(stopped)

	for name, songs := range map[string]*Songs{"before": before, "after": open(t, path)} {
		found, err := songs.Song(t.Context(), "aaaaaaaaaaa")
		if err != nil || found.Title != "Blue Sky" || !found.IsVideo || found.DurationMs != 200_000 {
			t.Errorf("%s: got %+v, %v", name, found, err)
		}
	}
}

func TestTheSourceKnowsTheOthers(t *testing.T) {
	songs := open(t, filepath.Join(t.TempDir(), "songs.json"))
	withoutLength, withoutArtist := shown("yt-bbbbbbbbbbb"), shown("yt-ccccccccccc")
	withoutLength.DurationMs, withoutArtist.Artists = 0, nil
	songs.Remember([]music.Song{withoutLength, withoutArtist, shown("sc-123")})

	for _, videoID := range []string{"bbbbbbbbbbb", "ccccccccccc"} {
		if _, err := songs.Song(t.Context(), videoID); !errors.Is(err, errUnknown) {
			t.Errorf("%s: got %v", videoID, err)
		}
	}
	if found, err := songs.Song(t.Context(), "ddddddddddd"); err != nil || found.Title != "From the source" {
		t.Errorf("got %+v, %v", found, err)
	}
}

func TestOldSongsAreForgotten(t *testing.T) {
	songs := open(t, filepath.Join(t.TempDir(), "songs.json"))
	songs.Remember([]music.Song{shown("yt-aaaaaaaaaaa")})
	var many []music.Song
	for number := range manySongs {
		many = append(many, shown(fmt.Sprintf("yt-%011d", number)))
	}
	songs.Remember(many)

	if len(songs.songs) != songsLeft {
		t.Errorf("%d are left", len(songs.songs))
	}
	if _, err := songs.Song(t.Context(), "aaaaaaaaaaa"); !errors.Is(err, errUnknown) {
		t.Errorf("the oldest one is still there: %v", err)
	}
}
