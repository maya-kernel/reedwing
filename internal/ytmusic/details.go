package ytmusic

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/maya-kernel/reedwing/internal/music"
)

const separator = "•"

var (
	lengthPattern = regexp.MustCompile(`^(?:(\d{1,2}):)?(\d{1,2}):(\d{2})$`)
	yearPattern   = regexp.MustCompile(`^(19|20)\d{2}$`)
	countPattern  = regexp.MustCompile(`^([\d.,]+)\s?[KMB]? ` +
		`(plays?|views?|subscribers?|monthly audience|monthly listeners|songs?|tracks?|likes?|episodes?)$`)
	totalPattern   = regexp.MustCompile(`^\d+\+? (hours?|minutes?|seconds?)(, \d+ (minutes?|seconds?))?$`)
	minutesPattern = regexp.MustCompile(`^(?:(\d+) hr)?\s?(?:(\d+) min)?(?:\s?(\d+) sec)?$`)
	agoPattern     = regexp.MustCompile(`^(\d+)\s?(m|h|d|w|min|hr|minutes?|hours?|days?|weeks?) ago$`)
)

// releaseKinds are the words YouTube puts before a release.
var releaseKinds = map[string]music.ReleaseKind{
	"Album":  music.FullAlbum,
	"Single": music.Single,
	"EP":     music.EP,
}

var otherKinds = map[string]bool{
	"Song": true, "Video": true, "Artist": true, "Playlist": true, "Episode": true,
	"Podcast": true, "Profile": true, "Chart": true, "Mix": true,
}

// serviceNames own the playlists YouTube makes itself. They are nobody's name.
var serviceNames = map[string]bool{
	"YouTube": true, "YouTube Music": true, "YouTube Charts": true, "YT Music": true,
}

// details is what the small texts beside a title say, as in "Album • Artist • 2015".
type details struct {
	kind        string
	artists     []string
	artistID    string
	album       string
	albumID     string
	lengthMs    int64
	year        int
	songCount   int
	publishedOn string
}

// run is a piece of text, and where it leads.
type run struct {
	text     string
	browseID string
}

// read sorts one text into the details by what each part of it looks like.
func (found *details) read(text node) {
	for position, group := range groupsOf(text) {
		found.readGroup(group, position == 0)
	}
}

func groupsOf(text node) [][]run {
	var groups [][]run
	var group []run
	for _, part := range text.at("runs").items() {
		words := strings.TrimSpace(part.at("text").string())
		if words == separator {
			groups, group = append(groups, group), nil
			continue
		}
		if words != "" {
			group = append(group, run{
				text:     words,
				browseID: part.at("navigationEndpoint", "browseEndpoint", "browseId").string(),
			})
		}
	}
	return append(groups, group)
}

func (found *details) readGroup(group []run, isFirst bool) {
	if len(group) == 0 {
		return
	}
	words := group[0].text
	if len(group) == 1 && group[0].browseID == "" {
		_, isRelease := releaseKinds[words]
		if isFirst && (isRelease || otherKinds[words]) {
			found.kind = words
			return
		}
		if found.readFact(words) {
			return
		}
	}

	if strings.HasPrefix(group[0].browseID, albumPrefix) {
		found.album, found.albumID = words, group[0].browseID
		return
	}
	if len(found.artists) == 0 {
		found.readNames(group)
	}
}

// readFact understands texts that aren't names.
func (found *details) readFact(words string) bool {
	if length, isLength := lengthFrom(words); isLength {
		found.lengthMs = length
		return true
	}
	if totalPattern.MatchString(words) {
		return true
	}
	if yearPattern.MatchString(words) {
		found.year, _ = strconv.Atoi(words)
		return true
	}
	if count := countPattern.FindStringSubmatch(words); count != nil {
		if strings.HasPrefix(count[2], "song") || strings.HasPrefix(count[2], "track") {
			found.songCount, _ = strconv.Atoi(strings.ReplaceAll(count[1], ",", ""))
		}
		return true
	}
	if day, isDay := dayFrom(words, time.Now()); isDay {
		found.publishedOn = day
		return true
	}
	return false
}

func (found *details) readNames(group []run) {
	for _, part := range group {
		words := strings.Trim(part.text, ", ")
		if words == "" || words == "&" || words == "and" || serviceNames[words] {
			continue
		}
		if found.artistID == "" && IsArtistID(part.browseID) && len(found.artists) == 0 {
			found.artistID = part.browseID
		}
		if part.browseID != "" {
			found.artists = append(found.artists, words)
			continue
		}
		found.artists = append(found.artists, splitNames(words)...)
	}
}

// splitNames takes apart "A, B & C". "A & B" alone may be one band, so it stays.
func splitNames(words string) []string {
	names := strings.Split(words, ", ")
	if len(names) == 1 {
		return names
	}
	last := names[len(names)-1]
	if before, after, hasTwo := strings.Cut(last, " & "); hasTwo {
		names = append(names[:len(names)-1], before, after)
	}
	return names
}

// lengthFrom reads "3:45", "1:02:03" and "1 hr 5 min".
func lengthFrom(words string) (int64, bool) {
	parts := lengthPattern.FindStringSubmatch(words)
	if parts == nil {
		parts = minutesPattern.FindStringSubmatch(words)
	}
	if parts == nil || words == "" {
		return 0, false
	}

	var seconds int64
	for _, part := range parts[1:] {
		number, _ := strconv.ParseInt(orDefault(part, "0"), 10, 64)
		seconds = seconds*60 + number
	}
	return seconds * 1000, true
}

// dayFrom reads "Jun 21, 2024", "Jun 21" of the last twelve months and "3d ago".
func dayFrom(words string, now time.Time) (string, bool) {
	if day, err := time.Parse("Jan 2, 2006", words); err == nil {
		return day.Format(time.DateOnly), true
	}
	if day, err := time.Parse("Jan 2", words); err == nil {
		day = day.AddDate(now.Year(), 0, 0)
		if day.After(now.AddDate(0, 0, 1)) {
			day = day.AddDate(-1, 0, 0)
		}
		return day.Format(time.DateOnly), true
	}
	if ago := agoPattern.FindStringSubmatch(words); ago != nil {
		count, _ := strconv.Atoi(ago[1])
		days := map[byte]int{'d': 1, 'w': 7}[ago[2][0]]
		return now.AddDate(0, 0, -count*days).Format(time.DateOnly), true
	}
	return "", false
}
