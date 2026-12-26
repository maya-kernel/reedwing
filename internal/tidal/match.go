package tidal

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/videos"
)

// Two copies of one recording can differ this much in length. Another recording of the same
// song seldom comes this close.
const lengthToleranceMs = 3000

// fitOfSameLength counts for more than any number of artists.
const fitOfSameLength = 100

var (
	// titleBreak starts what is said about a song after its name, as in "Song (Live)",
	// "Song - Remastered 2011" and "Song feat. Somebody".
	titleBreak = regexp.MustCompile(`(?i)[(\[]| [-–—] | (?:feat|ft|featuring)\b`)
	// notePattern takes apart what comes after the name.
	notePattern = regexp.MustCompile(`[()\[\]]| [-–—] `)
	yearPattern = regexp.MustCompile(`^(19|20)\d{2}$`)
	// nameBreak is between the names in "A, B & C".
	nameBreak = regexp.MustCompile(`(?i)[,&;]| x `)
)

// asides start a note that doesn't say which recording it is: who sings along, or the film a
// song is from.
var asides = setOf("feat", "ft", "featuring", "with", "from")

// fillers are words that are the same recording with or without them. Its length tells
// album and single versions apart.
var fillers = setOf("official", "audio", "video", "music", "lyric", "lyrics", "lyrical", "full", "song",
	"remaster", "remastered", "original", "explicit", "album", "single", "version", "stereo", "hd", "4k")

// recording is what a song is called, in a form that can be compared.
type recording struct {
	name string
	// kind has the words that make it another recording, such as "live" and "remix".
	kind    []string
	artists []string
}

func describe(title, version string, artists []string) recording {
	name, notes := title, ""
	// A title can also begin with a bracket.
	if start := titleBreak.FindStringIndex(title); start != nil && lettersOf(title[:start[0]]) != "" {
		name, notes = title[:start[0]], title[start[0]:]
	}

	described := recording{name: lettersOf(name)}
	for _, note := range append(notePattern.Split(notes, -1), version) {
		described.kind = append(described.kind, wordsThatMatter(note)...)
	}
	slices.Sort(described.kind)
	described.kind = slices.Compact(described.kind)
	for _, artist := range artists {
		// "A & B" can be one band or two people.
		for _, name := range append(nameBreak.Split(artist, -1), artist) {
			if letters := lettersOf(name); letters != "" {
				described.artists = append(described.artists, letters)
			}
		}
	}
	return described
}

func wordsThatMatter(note string) []string {
	words := wordsOf(note)
	if len(words) == 0 || asides[words[0]] {
		return nil
	}
	return slices.DeleteFunc(words, func(word string) bool { return fillers[word] || yearPattern.MatchString(word) })
}

func (one recording) isSame(other recording) bool {
	sharesArtist := slices.ContainsFunc(one.artists, func(artist string) bool {
		return slices.Contains(other.artists, artist)
	})
	return one.name != "" && one.name == other.name && slices.Equal(one.kind, other.kind) && sharesArtist
}

// pick returns the track that is the same recording as a song, the closest in length when
// there are several. In doubt it returns none: the song still plays from elsewhere.
func pick(song music.Song, tracks []track) (track, bool) {
	if song.DurationMs <= 0 {
		return track{}, false
	}
	if song.IsVideo {
		return pickForVideo(song, tracks)
	}

	wanted := describe(song.Title, "", song.Artists)
	best, smallestDifference := track{}, int64(lengthToleranceMs+1)

	for _, offered := range tracks {
		difference := song.DurationMs - offered.DurationSeconds*1000
		difference = max(difference, -difference)
		isBetter := difference < smallestDifference ||
			difference == smallestDifference && isFromAlbum(offered, song.Album) && !isFromAlbum(best, song.Album)
		if isBetter && offered.isPlayable() && offered.IsExplicit == song.IsExplicit && wanted.isSame(offered.describe()) {
			best, smallestDifference = offered, difference
		}
	}
	return best, smallestDifference <= lengthToleranceMs
}

// pickForVideo returns the song in a music video. The video is often cut shorter or has an
// opening, so its length only helps to choose. A newer song of the same name mostly has other
// artists. Tidal's best answer comes first and wins when nothing else decides.
func pickForVideo(video music.Song, tracks []track) (track, bool) {
	wanted := videos.Describe(video)
	best, bestFit := track{}, 0
	for _, offered := range tracks {
		if !offered.isPlayable() || offered.IsExplicit != video.IsExplicit || !offered.isNamedIn(video) {
			continue
		}
		song := videos.Describe(offered.asSong())
		if !wanted.Holds(song) {
			continue
		}

		fit := wanted.CountArtists(song)
		if wanted.HasSameLength(song) {
			fit += fitOfSameLength
		}
		if fit > bestFit {
			best, bestFit = offered, fit
		}
	}
	return best, bestFit > 0
}

// isNamedIn says whether a video's title has everything that makes the track another
// recording, such as the name of who made a remix.
func (track track) isNamedIn(video music.Song) bool {
	words := wordsOf(video.Title)
	return !slices.ContainsFunc(track.describe().kind, func(word string) bool { return !slices.Contains(words, word) })
}

func (track track) asSong() music.Song {
	title := track.Title
	if track.Version != "" {
		title += " (" + track.Version + ")"
	}
	return music.Song{
		Title:      title,
		Artists:    track.artistNames(),
		DurationMs: track.DurationSeconds * 1000,
	}
}

func (track track) describe() recording {
	return describe(track.Title, track.Version, track.artistNames())
}

func (track track) artistNames() []string {
	names := make([]string, 0, len(track.Artists))
	for _, artist := range track.Artists {
		names = append(names, artist.Name)
	}
	return names
}

func (track track) isPlayable() bool {
	return track.AllowStreaming && track.StreamReady && track.AudioQuality == losslessQuality
}

func isFromAlbum(track track, album string) bool {
	return album != "" && lettersOf(track.Album.Title) == lettersOf(album)
}

// searchText is what to look for to find a song.
func searchText(song music.Song) string {
	if song.IsVideo {
		return videos.SearchText(song)
	}
	name := song.Title
	if start := titleBreak.FindStringIndex(name); start != nil && lettersOf(name[:start[0]]) != "" {
		name = name[:start[0]]
	}
	return strings.TrimSpace(song.Artists[0] + " " + name)
}

func lettersOf(text string) string {
	return strings.Join(wordsOf(text), "")
}

func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(letter rune) bool {
		return !unicode.IsLetter(letter) && !unicode.IsNumber(letter) && !unicode.IsMark(letter)
	})
}

func setOf(words ...string) map[string]bool {
	set := make(map[string]bool, len(words))
	for _, word := range words {
		set[word] = true
	}
	return set
}
