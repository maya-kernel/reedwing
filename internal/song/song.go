// Package song holds the types shared by everything that finds or plays a song.
package song

import (
	"errors"
	"strings"
)

const (
	maxTextLength = 300
	maxArtists    = 10
)

// Query describes the song a player is looking for.
type Query struct {
	Title         string   `json:"title"`
	Artists       []string `json:"artists"`
	Album         string   `json:"album"`
	DurationMs    int64    `json:"durationMs"`
	MusicBrainzID string   `json:"musicBrainzId"`
	ISRC          string   `json:"isrc"`
}

// Candidate is a song that may be the one asked for. The player decides.
type Candidate struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	DurationMs int64  `json:"durationMs"`
	Source     string `json:"source"`
}

// Validate reports why a query can't be searched for, or nil.
func (query Query) Validate() error {
	if strings.TrimSpace(query.Title) == "" {
		return errors.New("title is required")
	}
	if len(query.Title) > maxTextLength {
		return errors.New("title is too long")
	}
	if len(query.Artists) > maxArtists {
		return errors.New("too many artists")
	}

	for _, artist := range query.Artists {
		if len(artist) > maxTextLength {
			return errors.New("artist is too long")
		}
	}
	return nil
}

// SearchText is what a person would type to find the song.
func (query Query) SearchText() string {
	words := append([]string{}, query.Artists...)
	words = append(words, query.Title)
	return strings.Join(strings.Fields(strings.Join(words, " ")), " ")
}
