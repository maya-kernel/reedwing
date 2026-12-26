package song

import (
	"regexp"
	"strings"
)

const (
	videoPrefix = "yt-"
	trackPrefix = "sc-"
)

var (
	videoIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	trackIDPattern = regexp.MustCompile(`^[0-9]{1,20}$`)
)

// Place is a website that holds audio.
type Place int

const (
	YouTube Place = iota
	SoundCloud
)

// Address says where a song's audio is: the place, and the id it has there.
type Address struct {
	Place Place
	ID    string
}

// AddressFromID reads a candidate id. Ids come back from clients, so anything that
// isn't exactly one is refused.
func AddressFromID(id string) (Address, bool) {
	if videoID, isVideo := VideoFromID(id); isVideo {
		return Address{YouTube, videoID}, true
	}
	trackID, hasPrefix := strings.CutPrefix(id, trackPrefix)
	return Address{SoundCloud, trackID}, hasPrefix && trackIDPattern.MatchString(trackID)
}

// IDFromVideo makes a candidate id from a YouTube video id.
func IDFromVideo(videoID string) string {
	return videoPrefix + videoID
}

// IDFromTrack makes a candidate id from the number SoundCloud gives a song.
func IDFromTrack(trackID string) string {
	return trackPrefix + trackID
}

// VideoFromID returns the YouTube video id inside a candidate id.
func VideoFromID(id string) (string, bool) {
	videoID, hasPrefix := strings.CutPrefix(id, videoPrefix)
	return videoID, hasPrefix && videoIDPattern.MatchString(videoID)
}
