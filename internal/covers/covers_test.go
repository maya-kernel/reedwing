package covers

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

const (
	smallStill = "https://i.ytimg.com/vi/abcdefghijk/hqdefault.jpg?size=small"
	largeStill = "https://i.ytimg.com/vi/abcdefghijk/hq720.jpg"
	albumCover = "https://example.com/cover"
)

type fakeSource struct {
	songs    []music.Song
	still    string
	err      error
	isSilent bool
	searches atomic.Int32
}

func (source *fakeSource) Search(ctx context.Context, _ string, _ ytmusic.Kind, _ string) (ytmusic.Found, error) {
	source.searches.Add(1)
	if source.isSilent {
		<-ctx.Done()
		return ytmusic.Found{}, ctx.Err()
	}
	return ytmusic.Found{Songs: source.songs}, source.err
}

func (source *fakeSource) LargeStill(context.Context, string) (string, error) {
	return source.still, source.err
}

func open(t *testing.T, source Source) *Covers {
	t.Helper()
	covers, err := Open(source, filepath.Join(t.TempDir(), "covers.json"))
	if err != nil {
		t.Fatal(err)
	}
	return covers
}

func manyVideos(count int) []music.Song {
	var videos []music.Song
	for number := range count {
		videos = append(videos, video(fmt.Sprint("yt-", number)))
	}
	return videos
}

func video(id string) music.Song {
	return music.Song{ID: id, Title: "Example (Official Video)", Artists: []string{"Singer"}, ArtworkURL: smallStill, IsVideo: true}
}

func properSong() music.Song {
	return music.Song{ID: "yt-song", Title: "Example", Artists: []string{"Singer"}, ArtworkURL: albumCover}
}

func TestVideosGetTheBestPicture(t *testing.T) {
	tests := map[string]struct {
		source *fakeSource
		want   string
	}{
		"the song's cover":     {&fakeSource{songs: []music.Song{properSong()}, still: largeStill}, albumCover},
		"the large still":      {&fakeSource{still: largeStill}, largeStill},
		"the still it had":     {&fakeSource{}, smallStill},
		"nothing answers well": {&fakeSource{err: errors.New("broken")}, smallStill},
	}
	for name, test := range tests {
		songs := []music.Song{video("yt-video")}
		better := open(t, test.source).Improve(t.Context(), songs, nil, "")
		if better[0].ArtworkURL != test.want {
			t.Errorf("%s: got %s", name, better[0].ArtworkURL)
		}
		if songs[0].ArtworkURL != smallStill {
			t.Errorf("%s: changed the list it was given", name)
		}
	}
}

func TestKnownSongsSaveASearch(t *testing.T) {
	source := &fakeSource{}
	better := open(t, source).Improve(t.Context(), []music.Song{video("yt-video")}, []music.Song{properSong()}, "")
	if better[0].ArtworkURL != albumCover || source.searches.Load() != 0 {
		t.Errorf("got %s after %d searches", better[0].ArtworkURL, source.searches.Load())
	}
}

func TestCoversAreSearchedOnce(t *testing.T) {
	source := &fakeSource{}
	covers := open(t, source)
	for range 3 {
		covers.Improve(t.Context(), []music.Song{video("yt-video")}, nil, "")
	}
	if source.searches.Load() != 1 {
		t.Errorf("searched %d times", source.searches.Load())
	}
}

func TestALongListIsFinishedSlowly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := &fakeSource{songs: []music.Song{properSong()}, still: largeStill}
		covers := open(t, source)
		ctx, stop := context.WithCancel(t.Context())
		go covers.Run(ctx)
		defer stop()

		videos := manyVideos(maxListSearches * 2)
		covers.Improve(t.Context(), videos, nil, "")
		if source.searches.Load() != maxAllowance {
			t.Errorf("searched %d times at once", source.searches.Load())
		}

		time.Sleep(maxListSearches * 2 * allowanceEvery)
		better := covers.Improve(t.Context(), videos, nil, "")
		if source.searches.Load() != maxListSearches {
			t.Errorf("searched %d times", source.searches.Load())
		}
		for position, song := range better {
			if hasCover := song.ArtworkURL == albumCover; hasCover != (position < maxListSearches) {
				t.Errorf("song %d has %s", position, song.ArtworkURL)
			}
		}
	})
}

func TestCoversWaitWhileYouTubeRefuses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := &fakeSource{err: ytmusic.ErrRefused}
		covers := open(t, source)
		covers.Improve(t.Context(), manyVideos(1), nil, "")
		covers.findWaiting(t.Context())

		source.err, source.songs = nil, []music.Song{properSong()}
		covers.findWaiting(t.Context())
		if source.searches.Load() != 1 {
			t.Errorf("searched %d times while YouTube refuses", source.searches.Load())
		}
		time.Sleep(pauseAfterRefusal + allowanceEvery)
		covers.findWaiting(t.Context())
		if better := covers.Improve(t.Context(), manyVideos(1), nil, ""); better[0].ArtworkURL != albumCover {
			t.Errorf("got %s", better[0].ArtworkURL)
		}
	})
}

func TestCoversSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "covers.json")
	source := &fakeSource{songs: []music.Song{properSong()}}
	for range 2 {
		covers, err := Open(source, path)
		if err != nil {
			t.Fatal(err)
		}
		if better := covers.Improve(t.Context(), manyVideos(1), nil, ""); better[0].ArtworkURL != albumCover {
			t.Errorf("got %s", better[0].ArtworkURL)
		}
		covers.save()
	}
	if source.searches.Load() != 1 {
		t.Errorf("searched %d times", source.searches.Load())
	}
}

func TestOnlySomeVideosWait(t *testing.T) {
	var waiting waiting
	for _, video := range manyVideos(maxWaiting + 1) {
		waiting.add(request{video: video})
		waiting.add(request{video: video})
	}
	count := 0
	first, _ := waiting.next()
	for isThere := true; isThere; count++ {
		_, isThere = waiting.next()
	}
	if count != maxWaiting || first.video.ID != "yt-1" {
		t.Errorf("%d waited, and first %s", count, first.video.ID)
	}
}

func TestSearchesStopWhenThereWereTooMany(t *testing.T) {
	source := &fakeSource{still: largeStill}
	covers := open(t, source)
	for number := range maxAllowance * 2 {
		better := covers.Improve(t.Context(), []music.Song{video(fmt.Sprint("yt-", number))}, nil, "")
		if better[0].ArtworkURL != largeStill {
			t.Fatalf("got %s", better[0].ArtworkURL)
		}
	}
	if source.searches.Load() != maxAllowance {
		t.Errorf("searched %d times", source.searches.Load())
	}
}

func TestTheAllowanceComesBackSlowly(t *testing.T) {
	var searches allowance
	now := time.Now()
	for searches.take(now) {
	}
	if searches.take(now.Add(allowanceEvery / 2)) {
		t.Error("came back too soon")
	}
	if !searches.take(now.Add(allowanceEvery)) || searches.take(now.Add(allowanceEvery)) {
		t.Error("one search should have come back")
	}
}

func TestASlowSearchDoesNotHoldUpTheList(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	source := &fakeSource{still: largeStill, isSilent: true}
	better := open(t, source).Improve(ctx, []music.Song{video("yt-video")}, nil, "")
	if better[0].ArtworkURL != largeStill {
		t.Errorf("got %s", better[0].ArtworkURL)
	}
}
