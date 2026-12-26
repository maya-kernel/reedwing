// Package listed remembers the songs Reedwing has shown in its lists. YouTube Music
// describes some videos only there: asked about one of them directly, it says nothing.
package listed

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/jsonfile"
	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	saveEvery = time.Minute

	manySongs = 10_000
	// Forgetting many at once keeps it from sorting them all for every new list.
	songsLeft = 9_000
)

// Source describes a single video.
type Source interface {
	Song(ctx context.Context, videoID string) (music.Song, error)
}

type listedSong struct {
	Song     music.Song `json:"song"`
	ListedAt time.Time  `json:"listedAt"`
}

// Songs is safe for concurrent use.
type Songs struct {
	source Source
	path   string

	mutex sync.Mutex
	// songs are kept by their video's id.
	songs     map[string]listedSong
	isChanged bool
}

// Open reads what was remembered before a restart: players keep their queues too.
func Open(source Source, path string) (*Songs, error) {
	songs := map[string]listedSong{}
	if err := jsonfile.Read(path, &songs); err != nil {
		return nil, err
	}
	return &Songs{source: source, path: path, songs: songs}, nil
}

// Song returns what is known about a video, and asks the source about the others.
func (songs *Songs) Song(ctx context.Context, videoID string) (music.Song, error) {
	songs.mutex.Lock()
	known, isKnown := songs.songs[videoID]
	songs.mutex.Unlock()
	if isKnown {
		return known.Song, nil
	}
	return songs.source.Song(ctx, videoID)
}

// Remember keeps the songs of a list. Those without a length are left out: it takes one to
// recognise a recording.
func (songs *Songs) Remember(list []music.Song) {
	songs.mutex.Lock()
	defer songs.mutex.Unlock()

	now := time.Now()
	for _, shown := range list {
		videoID, isVideo := song.VideoFromID(shown.ID)
		if !isVideo || shown.DurationMs <= 0 || len(shown.Artists) == 0 {
			continue
		}
		shown.ArtworkURL = ""
		songs.songs[videoID] = listedSong{Song: shown, ListedAt: now}
		songs.isChanged = true
	}
	if len(songs.songs) > manySongs {
		songs.forgetOldest()
	}
}

// forgetOldest needs the mutex held.
func (songs *Songs) forgetOldest() {
	oldestFirst := slices.SortedFunc(maps.Keys(songs.songs), func(first, second string) int {
		byTime := songs.songs[first].ListedAt.Compare(songs.songs[second].ListedAt)
		return cmp.Or(byTime, cmp.Compare(first, second))
	})
	for _, videoID := range oldestFirst[:len(oldestFirst)-songsLeft] {
		delete(songs.songs, videoID)
	}
}

// Run saves what is new now and then, until the context ends.
func (songs *Songs) Run(ctx context.Context) {
	for {
		select {
		case <-time.After(saveEvery):
			songs.save()
		case <-ctx.Done():
			songs.save()
			return
		}
	}
}

func (songs *Songs) save() {
	songs.mutex.Lock()
	isChanged, all := songs.isChanged, maps.Clone(songs.songs)
	songs.isChanged = false
	songs.mutex.Unlock()

	if !isChanged {
		return
	}
	if err := jsonfile.Write(songs.path, all); err != nil {
		slog.Warn("could not save the listed songs", "error", err)
	}
}
