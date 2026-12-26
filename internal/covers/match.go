package covers

import (
	"math"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/videos"
)

type coveredSong struct {
	videos.Description
	cover string
}

// describeAll leaves out songs that only have a still themselves.
func describeAll(songs []music.Song) []coveredSong {
	var described []coveredSong
	for _, song := range songs {
		if song.ArtworkURL != "" && !hasStill(song) {
			described = append(described, coveredSong{videos.Describe(song), song.ArtworkURL})
		}
	}
	return described
}

// coverAmong returns the cover of the song in the video. When several fit, it is the one
// closest in length: an artist can have an older song of the same name.
func coverAmong(songs []coveredSong, video music.Song) string {
	described := videos.Describe(video)
	cover, smallestDifference := "", int64(math.MaxInt64)
	for _, song := range songs {
		difference := described.LengthDifference(song.Description)
		if difference < smallestDifference && described.Holds(song.Description) {
			cover, smallestDifference = song.cover, difference
		}
	}
	return cover
}
