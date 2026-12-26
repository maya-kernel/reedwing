package finder

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/maya-kernel/reedwing/internal/lavalink"
	"github.com/maya-kernel/reedwing/internal/song"
)

type fakeCatalogues struct {
	music, videos []string
	err           error
}

func (fake fakeCatalogues) Search(_ context.Context, catalogue lavalink.Catalogue, _ string) ([]song.Candidate, error) {
	if catalogue == lavalink.YouTubeMusic {
		return candidates(fake.music), fake.err
	}
	return candidates(fake.videos), fake.err
}

type fakeBackup struct {
	found []string
	err   error
}

func (fake fakeBackup) Search(context.Context, string) ([]song.Candidate, error) {
	return candidates(fake.found), fake.err
}

func candidates(ids []string) []song.Candidate {
	var found []song.Candidate
	for _, id := range ids {
		found = append(found, song.Candidate{ID: id})
	}
	return found
}

func TestFind(t *testing.T) {
	stopped := errors.New("stopped")
	cases := map[string]struct {
		catalogues fakeCatalogues
		backup     fakeBackup
		want       []string
		wantErr    bool
	}{
		"music first, with room for videos": {
			catalogues: fakeCatalogues{music: []string{"m1", "m2", "m3", "m4"}, videos: []string{"v1", "v2", "v3"}},
			want:       []string{"m1", "m2", "m3", "v1", "v2"},
		},
		"no repeats": {
			catalogues: fakeCatalogues{music: []string{"m1", "m2"}, videos: []string{"m1", "v1"}},
			want:       []string{"m1", "m2", "v1"},
		},
		"only music": {
			catalogues: fakeCatalogues{music: []string{"m1", "m2", "m3", "m4", "m5", "m6"}},
			want:       []string{"m1", "m2", "m3", "m4", "m5"},
		},
		"only videos": {
			catalogues: fakeCatalogues{videos: []string{"v1", "v2", "v3", "v4", "v5", "v6"}},
			want:       []string{"v1", "v2", "v3", "v4", "v5"},
		},
		"backup when the catalogues stop": {
			catalogues: fakeCatalogues{err: stopped},
			backup:     fakeBackup{found: []string{"b1"}},
			want:       []string{"b1"},
		},
		"nothing works": {
			catalogues: fakeCatalogues{err: stopped},
			backup:     fakeBackup{err: stopped},
			wantErr:    true,
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			found, err := New(test.catalogues, test.backup, fakeBackup{}).Find(t.Context(), song.Query{Title: "Song"}, song.MusicAndVideos)
			if (err != nil) != test.wantErr {
				t.Fatalf("error %v", err)
			}

			var ids []string
			for _, candidate := range found {
				ids = append(ids, candidate.ID)
			}
			if !slices.Equal(ids, test.want) {
				t.Fatalf("got %v, want %v", ids, test.want)
			}
		})
	}
}

// stuckOnce hangs or fails on the first search of each catalogue, then answers.
type stuckOnce struct {
	hang  bool
	mutex sync.Mutex
	asked map[lavalink.Catalogue]bool
}

func (stuck *stuckOnce) Search(ctx context.Context, catalogue lavalink.Catalogue, _ string) ([]song.Candidate, error) {
	stuck.mutex.Lock()
	isFirst := !stuck.asked[catalogue]
	stuck.asked[catalogue] = true
	stuck.mutex.Unlock()

	if !isFirst {
		return candidates([]string{string(catalogue)}), nil
	}
	if stuck.hang {
		<-ctx.Done()
	}
	return nil, errors.New("dead connection")
}

func TestFindTriesAgain(t *testing.T) {
	for name, hang := range map[string]bool{"after a failure": false, "after a silence": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				catalogues := &stuckOnce{hang: hang, asked: map[lavalink.Catalogue]bool{}}
				found, err := New(catalogues, fakeBackup{}, fakeBackup{}).Find(t.Context(), song.Query{Title: "Song"}, song.MusicAndVideos)
				if err != nil || len(found) != 2 {
					t.Fatalf("got %v, %v", found, err)
				}
			})
		})
	}
}

// refusing counts how often YouTube is asked while it answers nothing.
type refusing struct{ searches atomic.Int32 }

func (refusing *refusing) Search(context.Context, lavalink.Catalogue, string) ([]song.Candidate, error) {
	refusing.searches.Add(1)
	return nil, lavalink.ErrNoAnswer
}

func TestARefusalLeavesYouTubeAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		catalogues := &refusing{}
		finder := New(catalogues, fakeBackup{found: []string{"b1"}}, fakeBackup{})
		find := func() {
			t.Helper()
			found, err := finder.Find(t.Context(), song.Query{Title: "Song"}, song.MusicAndVideos)
			if err != nil || len(found) != 1 || found[0].ID != "b1" {
				t.Fatalf("got %v, %v", found, err)
			}
		}

		const bothCatalogues = 2
		find()
		find()
		if asked := catalogues.searches.Load(); asked != maxTries*bothCatalogues {
			t.Errorf("asked %d times", asked)
		}
		time.Sleep(restAfterRefusal)
		find()
		if asked := catalogues.searches.Load(); asked != 2*maxTries*bothCatalogues {
			t.Errorf("asked %d times after the rest", asked)
		}
	})
}

// known gives whole candidates, as the comparison needs them.
type known []song.Candidate

func (found known) Search(context.Context, string) ([]song.Candidate, error) { return found, nil }

type knownCatalogues struct{ known }

func (found knownCatalogues) Search(ctx context.Context, _ lavalink.Catalogue, text string) ([]song.Candidate, error) {
	return found.known.Search(ctx, text)
}

func TestSoundCloudIsOnlyForWhatYouTubeLacks(t *testing.T) {
	query := song.Query{Title: "Song", Artists: []string{"Singer"}, DurationMs: 200_000}
	right := song.Candidate{ID: "right", Title: "Song", Artist: "Singer", DurationMs: 201_000}
	wrong := song.Candidate{ID: "wrong", Title: "Song", Artist: "Singer", DurationMs: 300_000}
	track := song.Candidate{ID: "track", Title: "Song", Artist: "singer", DurationMs: 200_000}

	for name, test := range map[string]struct {
		onYouTube song.Candidate
		want      []string
	}{
		"YouTube has it":   {right, []string{"right"}},
		"YouTube lacks it": {wrong, []string{"wrong", "track"}},
	} {
		finder := New(knownCatalogues{known{test.onYouTube}}, known{}, known{wrong, track})
		found, err := finder.Find(t.Context(), query, song.MusicAndVideos)
		if err != nil || !slices.EqualFunc(found, test.want, func(candidate song.Candidate, id string) bool {
			return candidate.ID == id
		}) {
			t.Errorf("%s: got %+v, %v", name, found, err)
		}
	}
}

func TestFindInMusicOnly(t *testing.T) {
	stopped := errors.New("stopped")
	backup := fakeBackup{found: []string{"b1"}}

	catalogues := fakeCatalogues{music: []string{"m1", "m2"}, videos: []string{"v1"}}
	found, err := New(catalogues, backup, backup).Find(t.Context(), song.Query{Title: "Song"}, song.MusicOnly)
	if err != nil || len(found) != 2 || found[0].ID != "m1" || found[1].ID != "m2" {
		t.Fatalf("got %v, %v", found, err)
	}

	// The backup searches ordinary YouTube, and then there is SoundCloud, which this listener doesn't want.
	found, err = New(fakeCatalogues{err: stopped}, backup, backup).Find(t.Context(), song.Query{Title: "Song"}, song.MusicOnly)
	if err == nil {
		t.Fatalf("got %v instead of an error", found)
	}
}
