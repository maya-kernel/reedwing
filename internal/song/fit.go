package song

import (
	"strings"
	"unicode"
)

// Two recordings of one song can differ this much in length.
const lengthToleranceMs = 10_000

// Fits says whether something with these details is probably the song a query asks for.
// The artists can be in the title, as they are on ordinary videos.
func (query Query) Fits(title string, artists []string, durationMs int64) bool {
	difference := durationMs - query.DurationMs
	if query.DurationMs > 0 && durationMs > 0 && max(difference, -difference) > lengthToleranceMs {
		return false
	}

	wanted, offered := letters(query.Title), letters(title)
	if wanted == "" || offered == "" || !strings.Contains(offered, wanted) && !strings.Contains(wanted, offered) {
		return false
	}
	if len(query.Artists) == 0 {
		return true
	}
	artist := letters(query.Artists[0])
	if strings.Contains(offered, artist) {
		return true
	}
	for _, other := range artists {
		if other := letters(other); other != "" && (strings.Contains(artist, other) || strings.Contains(other, artist)) {
			return true
		}
	}
	return false
}

// letters leaves only what counts when comparing names.
func letters(text string) string {
	return strings.Map(func(letter rune) rune {
		if unicode.IsLetter(letter) || unicode.IsNumber(letter) || unicode.IsMark(letter) {
			return unicode.ToLower(letter)
		}
		return -1
	}, text)
}
