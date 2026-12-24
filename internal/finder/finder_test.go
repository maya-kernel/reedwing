package finder

import (
	"context"
	"errors"
	"slices"
	"testing"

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
			found, err := New(test.catalogues, test.backup).Find(t.Context(), song.Query{Title: "Song"})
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
