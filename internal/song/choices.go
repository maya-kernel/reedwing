package song

import (
	"errors"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/music"
)

// Sound is how large the audio of prepared songs may be.
type Sound string

const (
	BestSound  Sound = "best"
	SmallSound Sound = "small"
	// LosslessSound isn't a choice: it is what the best is for keys the host allows it.
	LosslessSound Sound = "lossless"
)

// Places says where to search.
type Places string

const (
	MusicOnly      Places = "music"
	MusicAndVideos Places = "all"
)

// Every language adds a row to Home.
const maxLanguages = 5

// ErrChoice means a choice doesn't exist.
var ErrChoice = errors.New("there is no such choice")

// Choices is what a listener wants. Everything is on unless they switch it off, so
// choices saved before there was more to choose still fit.
type Choices struct {
	Sound  Sound  `json:"sound"`
	Places Places `json:"places"`

	AbilitiesOff []ability.Ability `json:"abilitiesOff,omitempty"`
	HomeOff      []music.Category  `json:"homeOff,omitempty"`
	// Languages are codes of languages to have music in on Home.
	Languages    []string `json:"languages,omitempty"`
	HideExplicit bool     `json:"hideExplicit,omitempty"`
}

// DefaultChoices suits a listener who picked nothing.
func DefaultChoices() Choices {
	return Choices{Sound: BestSound, Places: MusicAndVideos}
}

// Validate returns ErrChoice for a choice that doesn't exist, or nil.
func (choices Choices) Validate() error {
	isSound := choices.Sound == BestSound || choices.Sound == SmallSound
	isPlaces := choices.Places == MusicOnly || choices.Places == MusicAndVideos
	if !isSound || !isPlaces || ability.Check(choices.AbilitiesOff) != nil {
		return ErrChoice
	}

	for _, category := range choices.HomeOff {
		if !music.IsCategory(category) {
			return ErrChoice
		}
	}
	for _, language := range choices.Languages {
		if music.LanguageName(language) == "" {
			return ErrChoice
		}
	}
	if len(choices.Languages) > maxLanguages {
		return ErrChoice
	}
	return nil
}
