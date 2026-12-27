package hls

import (
	"bufio"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	playlistStart = "#EXTM3U"

	// Used when a playlist doesn't say how long its pieces are.
	usualPieceLength = 6 * time.Second
	longestPiece     = time.Minute
)

var (
	errNoPlaylist  = errors.New("the station's playlist can't be read")
	errUnsupported = errors.New("the station sends its pieces in a way that can't be joined")
)

type version struct {
	address   string
	bandwidth int
	hasVideo  bool
}

type piece struct {
	address  string
	number   int
	duration time.Duration
}

type playlist struct {
	pieces      []piece
	pieceLength time.Duration
	hasEnded    bool
}

// versionsIn returns the qualities a playlist offers; none when it lists pieces itself.
func versionsIn(content string, base *url.URL) []version {
	var versions []version
	var next *version
	for line := range linesOf(content) {
		if list, isVersion := strings.CutPrefix(line, "#EXT-X-STREAM-INF:"); isVersion {
			attributes := attributesIn(list)
			bandwidth, _ := strconv.Atoi(attributes["BANDWIDTH"])
			next = &version{bandwidth: bandwidth, hasVideo: attributes["RESOLUTION"] != ""}
			continue
		}
		if next == nil || strings.HasPrefix(line, "#") {
			continue
		}
		if address, isValid := resolve(base, line); isValid {
			next.address = address
			versions = append(versions, *next)
		}
		next = nil
	}
	return versions
}

// bestOf prefers sound alone, as good as it gets. With pictures, which are thrown away,
// the smallest will do.
func bestOf(versions []version) version {
	best := versions[0]
	for _, other := range versions[1:] {
		isBetter := other.bandwidth > best.bandwidth
		if other.hasVideo {
			isBetter = other.bandwidth < best.bandwidth
		}
		if other.hasVideo != best.hasVideo {
			isBetter = best.hasVideo
		}
		if isBetter {
			best = other
		}
	}
	return best
}

func parsePlaylist(content string, base *url.URL) (playlist, error) {
	if !strings.HasPrefix(strings.TrimPrefix(content, "\ufeff"), playlistStart) {
		return playlist{}, errNoPlaylist
	}
	parsed := playlist{pieceLength: usualPieceLength}
	number := 0
	var duration time.Duration
	for line := range linesOf(content) {
		name, value, _ := strings.Cut(line, ":")
		switch name {
		case "#EXT-X-TARGETDURATION":
			parsed.pieceLength = lengthFrom(value, usualPieceLength)
		case "#EXT-X-MEDIA-SEQUENCE":
			number, _ = strconv.Atoi(value)
		case "#EXTINF":
			seconds, _, _ := strings.Cut(value, ",")
			duration = lengthFrom(seconds, parsed.pieceLength)
		case "#EXT-X-ENDLIST":
			parsed.hasEnded = true
		case "#EXT-X-KEY":
			if attributesIn(value)["METHOD"] != "NONE" {
				return playlist{}, errUnsupported
			}
		case "#EXT-X-MAP", "#EXT-X-BYTERANGE":
			return playlist{}, errUnsupported
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if address, isValid := resolve(base, line); isValid {
			parsed.pieces = append(parsed.pieces, piece{address: address, number: number, duration: duration})
		}
		number++
	}
	return parsed, nil
}

func linesOf(content string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		scanner := bufio.NewScanner(strings.NewReader(content))
		scanner.Buffer(nil, maxPlaylistBytes)
		for scanner.Scan() {
			if line := strings.TrimSpace(scanner.Text()); line != "" && !yield(line) {
				return
			}
		}
	}
}

// attributesIn reads NAME=value,NAME="value, with commas".
func attributesIn(list string) map[string]string {
	attributes := map[string]string{}
	for list != "" {
		name, rest, hasValue := strings.Cut(list, "=")
		if !hasValue {
			break
		}
		var value string
		if quoted, isQuoted := strings.CutPrefix(rest, `"`); isQuoted {
			value, rest, _ = strings.Cut(quoted, `"`)
			rest = strings.TrimPrefix(rest, ",")
		} else {
			value, rest, _ = strings.Cut(rest, ",")
		}
		attributes[strings.TrimSpace(name)] = value
		list = rest
	}
	return attributes
}

func lengthFrom(seconds string, otherwise time.Duration) time.Duration {
	value, err := strconv.ParseFloat(strings.TrimSpace(seconds), 64)
	if err != nil || !(value > 0) {
		return otherwise
	}
	return time.Duration(min(value, longestPiece.Seconds()) * float64(time.Second))
}

func resolve(base *url.URL, address string) (string, bool) {
	resolved, err := base.Parse(address)
	if err != nil || (resolved.Scheme != "http" && resolved.Scheme != "https") {
		return "", false
	}
	return resolved.String(), true
}
