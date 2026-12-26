package tidal

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	manifestKind = "application/dash+xml"
	flacCodec    = "flac"
	numberMark   = "$Number$"
	audioDomain  = ".tidal.com"
	// A piece is about four seconds long.
	maxPieces = 5000
)

var errManifest = errors.New("Tidal's list of pieces can't be used")

// manifest says where the pieces of a song are.
type manifest struct {
	// start is the address of what comes before the first piece.
	start  string
	pieces []string
}

// dashList is the part of an MPEG-DASH file that Tidal uses.
type dashList struct {
	Sets []struct {
		Protection []struct{} `xml:"ContentProtection"`
		Versions   []struct {
			Codec      string     `xml:"codecs,attr"`
			Protection []struct{} `xml:"ContentProtection"`
			Template   struct {
				Start string `xml:"initialization,attr"`
				Piece string `xml:"media,attr"`
				First int    `xml:"startNumber,attr"`
				Parts []struct {
					Repeats int `xml:"r,attr"`
				} `xml:"SegmentTimeline>S"`
			} `xml:"SegmentTemplate"`
		} `xml:"Representation"`
	} `xml:"Period>AdaptationSet"`
}

// readManifest only accepts one song in open FLAC. Protected songs are left alone.
func readManifest(content []byte) (manifest, error) {
	var list dashList
	if err := xml.Unmarshal(content, &list); err != nil {
		return manifest{}, fmt.Errorf("%w: %w", errManifest, err)
	}
	if len(list.Sets) != 1 || len(list.Sets[0].Versions) != 1 {
		return manifest{}, fmt.Errorf("%w: it doesn't hold one song", errManifest)
	}
	version := list.Sets[0].Versions[0]
	if len(list.Sets[0].Protection)+len(version.Protection) > 0 || version.Codec != flacCodec {
		return manifest{}, fmt.Errorf("%w: the song is protected or not FLAC", errManifest)
	}

	template := version.Template
	if !isAudioAddress(template.Start) || !isAudioAddress(template.Piece) || !strings.Contains(template.Piece, numberMark) {
		return manifest{}, fmt.Errorf("%w: an address is wrong", errManifest)
	}
	count := 0
	for _, part := range template.Parts {
		if part.Repeats < 0 || part.Repeats >= maxPieces {
			return manifest{}, fmt.Errorf("%w: it repeats too often", errManifest)
		}
		count += 1 + part.Repeats
	}
	if count == 0 || count > maxPieces {
		return manifest{}, fmt.Errorf("%w: it has %d pieces", errManifest, count)
	}

	pieces := make([]string, count)
	for position := range pieces {
		pieces[position] = strings.ReplaceAll(template.Piece, numberMark, strconv.Itoa(template.First+position))
	}
	return manifest{start: template.Start, pieces: pieces}, nil
}

// isAudioAddress keeps anything but Tidal's own servers from being asked for.
func isAudioAddress(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Scheme == "https" && parsed.Port() == "" && strings.HasSuffix(parsed.Hostname(), audioDomain)
}
