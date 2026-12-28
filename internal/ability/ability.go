// Package ability lists what Reedwing can do besides finding and playing songs. The host
// and each listener can switch these off.
package ability

import (
	"errors"
	"maps"
	"slices"
)

// Ability is one thing Reedwing can do. The names are part of the contract in docs/API.md.
type Ability string

const (
	Search   Ability = "search"
	Pages    Ability = "pages"
	Radio    Ability = "radio"
	Home     Ability = "home"
	Moods    Ability = "moods"
	Import   Ability = "import"
	Lyrics   Ability = "lyrics"
	Download Ability = "download"
	Skips    Ability = "skips"
	Podcasts Ability = "podcasts"
	Stations Ability = "stations"
)

// ErrUnknown means there is no such ability.
var ErrUnknown = errors.New("there is no such ability")

var all = []Ability{Search, Pages, Radio, Home, Moods, Import, Lyrics, Download, Skips, Podcasts, Stations}

// All returns every ability, in the order to show them.
func All() []Ability {
	return slices.Clone(all)
}

// Check returns ErrUnknown unless every ability exists.
func Check(abilities []Ability) error {
	for _, ability := range abilities {
		if !slices.Contains(all, ability) {
			return ErrUnknown
		}
	}
	return nil
}

// Known leaves out abilities that a file names from before they were removed.
func Known(abilities []Ability) []Ability {
	return slices.DeleteFunc(slices.Clone(abilities), func(ability Ability) bool {
		return !slices.Contains(all, ability)
	})
}

// Exceptions are one key's own switches. They win over the host's general ones.
type Exceptions map[Ability]bool

// Check returns ErrUnknown unless every ability exists.
func (exceptions Exceptions) Check() error {
	for ability := range exceptions {
		if !slices.Contains(all, ability) {
			return ErrUnknown
		}
	}
	return nil
}

// Known leaves out abilities that a file names from before they were removed.
func (exceptions Exceptions) Known() Exceptions {
	known := maps.Clone(exceptions)
	maps.DeleteFunc(known, func(ability Ability, _ bool) bool {
		return !slices.Contains(all, ability)
	})
	return known
}

// Granted returns what the host lets a key use.
func Granted(switchedOff []Ability, exceptions Exceptions) []Ability {
	return Without(all, func(ability Ability) bool {
		if isOn, isException := exceptions[ability]; isException {
			return !isOn
		}
		return slices.Contains(switchedOff, ability)
	})
}

// Without returns the abilities that aren't unwanted.
func Without(abilities []Ability, isUnwanted func(Ability) bool) []Ability {
	left := make([]Ability, 0, len(abilities))
	for _, ability := range abilities {
		if !isUnwanted(ability) {
			left = append(left, ability)
		}
	}
	return left
}
