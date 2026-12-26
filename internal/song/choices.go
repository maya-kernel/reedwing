package song

import "errors"

// Sound is how large the audio of prepared songs may be.
type Sound string

const (
	BestSound  Sound = "best"
	SmallSound Sound = "small"
)

// Places says where to search.
type Places string

const (
	MusicOnly      Places = "music"
	MusicAndVideos Places = "all"
)

// ErrChoice means a choice doesn't exist.
var ErrChoice = errors.New("there is no such choice")

// Choices is how a listener wants songs found and sent.
type Choices struct {
	Sound  Sound  `json:"sound"`
	Places Places `json:"places"`
}

// DefaultChoices suits a listener who picked nothing.
func DefaultChoices() Choices {
	return Choices{Sound: BestSound, Places: MusicAndVideos}
}

// Validate returns ErrChoice for a choice that doesn't exist, or nil.
func (choices Choices) Validate() error {
	isSound := choices.Sound == BestSound || choices.Sound == SmallSound
	isPlaces := choices.Places == MusicOnly || choices.Places == MusicAndVideos
	if !isSound || !isPlaces {
		return ErrChoice
	}
	return nil
}
