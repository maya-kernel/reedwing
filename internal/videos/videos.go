// Package videos finds out which song is in a music video. Titles of videos hold much
// besides the name of the song.
package videos

import (
	"slices"
	"strings"
	"unicode"

	"github.com/maya-kernel/reedwing/internal/music"
)

const (
	// A music video can have a long opening. Much more than that is another recording.
	maxLengthDifferenceMs = 2 * 60 * 1000
	// Film songs are often cut to half their length for the video.
	maxTimesLonger = 2
	// An artist rarely has two songs of the same length, so that makes up for a name
	// that only nearly fits.
	sameLengthMs = 10 * 1000
	// Shorter names are the start of too many others.
	minStartLetters = 8
	// Shorter names turn up inside other words.
	minNameLetters = 3
	// A video's title often goes on with the film, the actors and the label.
	maxSearchParts = 2
)

// titleBreaks end one part of a title, as in "Song (From "Film") | Singer".
const titleBreaks = "|｜丨()[]{}【】「」『』:;,/~•\"“”–—"

// fillers say nothing about the song.
var fillers = setOf("official", "video", "videos", "audio", "music", "song", "full", "lyrics", "lyric", "lyrical",
	"hd", "4k", "hq", "mv", "visualizer", "visualiser", "new", "latest")

// versions are other recordings of a song. Those have a cover of their own, or none.
var versions = setOf("live", "remix", "cover", "karaoke", "instrumental", "slowed", "reverb", "sped", "nightcore",
	"lofi", "lo", "mashup", "acoustic", "unplugged", "reprise", "mix", "edit", "version", "dance", "dj", "8d",
	"jukebox", "medley", "reaction", "concert", "session", "tribute", "bass", "boosted", "parody", "teaser", "trailer",
	"duet", "female", "male", "flip", "jhankar", "remake", "redux")

// Description is what a song or a video is called, in a form that can be compared.
type Description struct {
	parts    []string
	versions []string
	artists  []string
	// everything is the title and the artists in one, to look for a name in.
	everything string
	lengthMs   int64
}

// Describe takes a song or a video apart.
func Describe(song music.Song) Description {
	described := Description{lengthMs: song.DurationMs}
	for _, part := range partsOf(song.Title) {
		described.parts = append(described.parts, strings.Join(part, ""))
	}
	for _, word := range wordsOf(song.Title) {
		if versions[word] && !slices.Contains(described.versions, word) {
			described.versions = append(described.versions, word)
		}
	}
	slices.Sort(described.versions)
	for _, artist := range song.Artists {
		described.artists = append(described.artists, strings.Join(wordsOf(artist), ""))
	}
	described.everything = strings.Join(wordsOf(song.Title), "") + " " + strings.Join(described.artists, " ")
	return described
}

// LengthDifference is the largest one allowed when a length isn't known.
func (video Description) LengthDifference(song Description) int64 {
	if video.lengthMs <= 0 || song.lengthMs <= 0 {
		return maxLengthDifferenceMs
	}
	difference := video.lengthMs - song.lengthMs
	return max(difference, -difference)
}

// HasSameLength says whether a video and a song are about equally long.
func (video Description) HasSameLength(song Description) bool {
	return video.LengthDifference(song) <= sameLengthMs
}

// Holds says whether a video is of a song: a part of its title is the song's name, an
// artist is named, and it is the same kind of recording.
func (video Description) Holds(song Description) bool {
	return video.fitsLengthOf(song) && video.hasPart(song) &&
		slices.Equal(video.versions, song.versions) && video.CountArtists(song) > 0
}

func (video Description) fitsLengthOf(song Description) bool {
	isCut := video.lengthMs < song.lengthMs && song.lengthMs <= maxTimesLonger*video.lengthMs
	return isCut || video.LengthDifference(song) <= maxLengthDifferenceMs
}

// CountArtists returns how many of a song's artists a video names.
func (video Description) CountArtists(song Description) int {
	count := 0
	for _, artist := range song.artists {
		if video.names(artist) {
			count++
		}
	}
	return count
}

func (video Description) hasPart(song Description) bool {
	if len(song.parts) == 0 {
		return false
	}
	name := song.parts[0]
	isSameLength := video.HasSameLength(song)
	return slices.ContainsFunc(video.parts, func(part string) bool {
		return part == name || soundsLike(part, name) || isSameLength && nearlyFits(part, name)
	})
}

// nearlyFits says whether one name goes on where the other ends, or a short name sounds
// the same.
func nearlyFits(one, other string) bool {
	if hasSameSound(one, other) {
		return true
	}
	if len(one) > len(other) {
		one, other = other, one
	}
	rest, isStart := strings.CutPrefix(other, one)
	return isStart && len([]rune(one)) >= minStartLetters && !strings.ContainsFunc(rest, unicode.IsNumber)
}

func (video Description) names(artist string) bool {
	if len([]rune(artist)) < minNameLetters {
		return slices.Contains(video.artists, artist)
	}
	return strings.Contains(video.everything, artist)
}

// SearchText is what to look for to find the song in a video.
func SearchText(video music.Song) string {
	var words []string
	for _, part := range firstOf(partsOf(video.Title), maxSearchParts) {
		words = append(words, part...)
	}
	return strings.Join(append(words, firstOf(video.Artists, 1)...), " ")
}

// partsOf takes a title apart into the words of each part, without fillers. A title made
// of nothing else, such as "Music", keeps them.
func partsOf(title string) [][]string {
	title = strings.ReplaceAll(title, " - ", "|")
	var parts [][]string
	for _, part := range strings.FieldsFunc(title, isTitleBreak) {
		words := slices.DeleteFunc(wordsOf(part), func(word string) bool { return fillers[word] })
		if len(words) > 0 {
			parts = append(parts, words)
		}
	}
	if words := wordsOf(title); len(parts) == 0 && len(words) > 0 {
		parts = append(parts, words)
	}
	return parts
}

func isTitleBreak(letter rune) bool {
	return strings.ContainsRune(titleBreaks, letter)
}

func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(letter rune) bool {
		return !unicode.IsLetter(letter) && !unicode.IsNumber(letter) && !unicode.IsMark(letter)
	})
}

func firstOf[Value any](list []Value, count int) []Value {
	return list[:min(len(list), count)]
}

func setOf(words ...string) map[string]bool {
	set := make(map[string]bool, len(words))
	for _, word := range words {
		set[word] = true
	}
	return set
}
