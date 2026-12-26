package videos

import (
	"slices"
	"strings"
	"unicode"
)

const (
	// Shorter sounds fit too many names.
	minSoundLetters = 4
	// Enough when something else also says that it is the same song.
	minShortSoundLetters = 3
	// Between two scripts, longer ones may differ in one place: not everybody writes the
	// same letter for a sound.
	minLooseSoundLetters = 7

	silent = ' '
)

const (
	// The scripts of India lie next to each other in Unicode, each with the same letter
	// in the same place of its block.
	firstIndicLetter  = 0x0900
	lastIndicLetter   = 0x0D7F
	indicPlace        = 0x7F
	firstIndicNasal   = 0x01
	lastIndicNasal    = 0x02
	firstIndicSound   = 0x15
	indicSounds       = "kkggnccjjnttddnttddnnppbbn rrlllvsss "
	firstDottedLetter = 0x58
	dottedSounds      = "kkgjddp "
	firstIndicDigit   = 0x66
	lastIndicDigit    = 0x6F
)

// latinSounds are the letters that are written differently for the same sound, or are
// often left out. All others stand for themselves.
var latinSounds = map[rune]rune{
	'a': silent, 'e': silent, 'i': silent, 'o': silent, 'u': silent, 'y': silent, 'h': silent,
	'f': 'p', 'm': 'n', 'q': 'k', 'w': 'v', 'z': 'j',
}

// soundsLike compares names that are spelled differently or in different scripts, such as
// "हमारा गाना" and "Hamara Gaana".
func soundsLike(one, other string) bool {
	first, second := soundOf(one), soundOf(other)
	shortest := min(len(first), len(second))
	if shortest < minSoundLetters {
		return false
	}
	if slices.Equal(first, second) {
		return true
	}
	areTwoScripts := strings.ContainsFunc(one, isIndic) != strings.ContainsFunc(other, isIndic)
	return areTwoScripts && shortest >= minLooseSoundLetters && isOneLetterApart(first, second)
}

// hasSameSound also compares short names.
func hasSameSound(one, other string) bool {
	sound := soundOf(one)
	return len(sound) >= minShortSoundLetters && slices.Equal(sound, soundOf(other))
}

func isIndic(letter rune) bool {
	return letter >= firstIndicLetter && letter <= lastIndicLetter
}

// soundOf keeps the consonants, each once in a row.
func soundOf(name string) []rune {
	var sound []rune
	for _, letter := range name {
		letter = soundOfLetter(letter)
		if letter != silent && (len(sound) == 0 || sound[len(sound)-1] != letter) {
			sound = append(sound, letter)
		}
	}
	return sound
}

func soundOfLetter(letter rune) rune {
	if isIndic(letter) {
		return soundOfIndicLetter(int(letter & indicPlace))
	}
	if sound, isKnown := latinSounds[letter]; isKnown {
		return sound
	}
	return letter
}

func soundOfIndicLetter(place int) rune {
	switch {
	case place >= firstIndicNasal && place <= lastIndicNasal:
		return 'n'
	case place >= firstIndicSound && place < firstIndicSound+len(indicSounds):
		return rune(indicSounds[place-firstIndicSound])
	case place >= firstDottedLetter && place < firstDottedLetter+len(dottedSounds):
		return rune(dottedSounds[place-firstDottedLetter])
	case place >= firstIndicDigit && place <= lastIndicDigit:
		return rune('0' + place - firstIndicDigit)
	default:
		return silent
	}
}

// isOneLetterApart says whether one letter was changed, added or left out. A number never
// is: "Song 2" is another song.
func isOneLetterApart(one, other []rune) bool {
	if !slices.Equal(digitsOf(one), digitsOf(other)) {
		return false
	}
	if len(one) > len(other) {
		one, other = other, one
	}
	same := 0
	for same < len(one) && one[same] == other[same] {
		same++
	}
	rest := other[min(same+1, len(other)):]
	if len(one) == len(other) {
		return slices.Equal(one[min(same+1, len(one)):], rest)
	}
	return len(other) == len(one)+1 && slices.Equal(one[same:], rest)
}

func digitsOf(sound []rune) []rune {
	return slices.DeleteFunc(slices.Clone(sound), func(letter rune) bool { return !unicode.IsDigit(letter) })
}
