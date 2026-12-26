package covers

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/maya-kernel/reedwing/internal/music"
)

const (
	// A music video can have a long opening. Much more than that is another recording.
	maxLengthDifferenceMs = 2 * 60 * 1000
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
	"jukebox", "medley", "reaction", "concert", "session", "tribute", "bass", "boosted", "parody", "teaser", "trailer")

// description is what a song or a video is called, in a form that can be compared.
type description struct {
	parts    []string
	versions []string
	artists  []string
	// everything is the title and the artists in one, to look for a name in.
	everything string
	lengthMs   int64
	cover      string
}

func describe(song music.Song) description {
	described := description{lengthMs: song.DurationMs, cover: song.ArtworkURL}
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

// describeAll leaves out songs that only have a still themselves.
func describeAll(songs []music.Song) []description {
	var described []description
	for _, song := range songs {
		if song.ArtworkURL != "" && !hasStill(song) {
			described = append(described, describe(song))
		}
	}
	return described
}

// coverAmong returns the cover of the song in the video. When several fit, it is the one
// closest in length: an artist can have an older song of the same name.
func coverAmong(songs []description, video music.Song) string {
	described := describe(video)
	cover, smallestDifference := "", int64(math.MaxInt64)
	for _, song := range songs {
		difference := described.lengthDifference(song)
		if difference < smallestDifference && described.holds(song) {
			cover, smallestDifference = song.cover, difference
		}
	}
	return cover
}

// lengthDifference is the largest one allowed when a length isn't known.
func (video description) lengthDifference(song description) int64 {
	if video.lengthMs <= 0 || song.lengthMs <= 0 {
		return maxLengthDifferenceMs
	}
	difference := video.lengthMs - song.lengthMs
	return max(difference, -difference)
}

// holds says whether a video is of a song: a part of its title is the song's name, an
// artist is named, and it is the same kind of recording.
func (video description) holds(song description) bool {
	return video.lengthDifference(song) <= maxLengthDifferenceMs && video.hasPart(song) && slices.Equal(video.versions, song.versions) &&
		slices.ContainsFunc(song.artists, video.names)
}

func (video description) hasPart(song description) bool {
	if len(song.parts) == 0 {
		return false
	}
	name := song.parts[0]
	isSameLength := video.lengthDifference(song) <= sameLengthMs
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

func (video description) names(artist string) bool {
	if len([]rune(artist)) < minNameLetters {
		return slices.Contains(video.artists, artist)
	}
	return strings.Contains(video.everything, artist)
}

// searchText is what to look for to find the song in a video.
func searchText(video music.Song) string {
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
