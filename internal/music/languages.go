package music

import (
	"maps"
	"slices"
)

// languageNames are the languages people can choose music in.
var languageNames = map[string]string{
	"ar": "Arabic", "bho": "Bhojpuri", "bn": "Bengali", "de": "German", "en": "English", "es": "Spanish",
	"fr": "French", "gu": "Gujarati", "hi": "Hindi", "id": "Indonesian", "it": "Italian", "ja": "Japanese",
	"kn": "Kannada", "ko": "Korean", "ml": "Malayalam", "mr": "Marathi", "ne": "Nepali", "nl": "Dutch",
	"pa": "Punjabi", "pl": "Polish", "pt": "Portuguese", "ru": "Russian", "sv": "Swedish", "ta": "Tamil",
	"te": "Telugu", "th": "Thai", "tl": "Filipino", "tr": "Turkish", "uk": "Ukrainian", "ur": "Urdu",
	"vi": "Vietnamese", "zh": "Chinese",
}

// Language is a language people can choose music in.
type Language struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Languages returns them all by name.
func Languages() []Language {
	languages := make([]Language, 0, len(languageNames))
	for _, code := range slices.SortedFunc(maps.Keys(languageNames), byName) {
		languages = append(languages, Language{Code: code, Name: languageNames[code]})
	}
	return languages
}

func byName(first, second string) int {
	if languageNames[first] < languageNames[second] {
		return -1
	}
	return 1
}

// LanguageName returns a language's English name, or nothing when people can't choose it.
func LanguageName(code string) string {
	return languageNames[code]
}
