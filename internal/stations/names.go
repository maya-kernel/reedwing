package stations

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	soundQualityPattern  = regexp.MustCompile(`(?i)\b(\d+ ?k(bps|bit/s)?|hls|mp3|aac|hq)\b\+?`)
	emptyBracketsPattern = regexp.MustCompile(`[(\[][\s,/+-]*[)\]]`)
)

const looseEnds = " -|,+/"

// tidyName is a name as people would write it: without the sound quality, and with spaces
// and capitals where it was entered like an address (evergreen-tamil-radio).
func tidyName(name string) string {
	tidy := soundQualityPattern.ReplaceAllString(strings.ReplaceAll(name, "_", " "), " ")
	tidy = emptyBracketsPattern.ReplaceAllString(tidy, " ")
	tidy = strings.Trim(strings.Join(strings.Fields(tidy), " "), looseEnds)
	if tidy == "" {
		return strings.TrimSpace(name)
	}

	if !strings.Contains(tidy, " ") {
		tidy = strings.ReplaceAll(tidy, "-", " ")
	}
	if tidy == strings.ToLower(tidy) {
		tidy = withCapitals(tidy)
	}
	return tidy
}

func withCapitals(name string) string {
	words := strings.Fields(name)
	for position, word := range words {
		if word == "fm" || word == "am" {
			words[position] = strings.ToUpper(word)
			continue
		}
		letters := []rune(word)
		letters[0] = unicode.ToUpper(letters[0])
		words[position] = string(letters)
	}
	return strings.Join(words, " ")
}
