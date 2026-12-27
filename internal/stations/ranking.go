package stations

import (
	"cmp"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// How much more or less a click counts. The directory is open to all, so by clicks alone
// streams that one person runs from a rented server crowd out the real broadcasters.
const (
	onAirWeight     = 4.0
	inPiecesWeight  = 3.0
	publicWeight    = 2.0
	ownServerWeight = 0.25
	rentedWeight    = 0.125
)

const publicTag = "public radio"

// Where anyone can start a stream within minutes.
var rentedHosts = []string{
	"airtime.pro", "asurahosting.com", "caster.fm", "citrus3.com", "exclusive.radio",
	"fastcast4u.com", "listen2myradio.com", "mystreaming.net", "radio.co", "radioboss.fm",
	"radioca.st", "radiojar.com", "rcast.net", "shoutca.st", "streamerr.co", "uber.radio",
	"yesstreaming.net", "zeno.fm",
}

var (
	// 98.3, 101,4 or 1458 AM.
	frequencyPattern  = regexp.MustCompile(`(?i)(^|[^\d.,])((8[7-9]|9\d|10[0-8])[.,]\d{1,2}([^\d]|$)|(5[3-9]\d|[6-9]\d\d|1[0-7]\d\d) ?(am|khz)\b)`)
	televisionPattern = regexp.MustCompile(`(?i)\b(720|1080)p\b`)

	qualityPattern = regexp.MustCompile(`(?i)\b(\d+ ?k(bps|bit/s)?|hls|mp3|aac\+?)\b`)
	symbolPattern  = regexp.MustCompile(`[^\p{L}\p{M}\p{N}]+`)
)

// rank puts the broadcasters people listen to most first.
func rank(entries []entry) []entry {
	ranked := slices.DeleteFunc(slices.Clone(entries), func(entry entry) bool {
		return televisionPattern.MatchString(entry.Name)
	})
	slices.SortStableFunc(ranked, func(left, right entry) int {
		return cmp.Compare(weightOf(right), weightOf(left))
	})
	return ranked
}

func weightOf(entry entry) float64 {
	weight := float64(entry.Clicks)
	isOnAir := frequencyPattern.MatchString(entry.Name)
	switch {
	case isOnAir:
		weight *= onAirWeight
	case entry.IsHLS != 0:
		weight *= inPiecesWeight
	}
	if strings.Contains(strings.ToLower(entry.Tags), publicTag) {
		weight *= publicWeight
	}

	address, err := url.Parse(entry.URL)
	if err != nil {
		return 0
	}
	switch {
	case isRented(address.Hostname()):
		weight *= rentedWeight
	case !isOnAir && address.Port() != "" && address.Port() != "80" && address.Port() != "443":
		weight *= ownServerWeight
	}
	return weight
}

func isRented(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return slices.ContainsFunc(rentedHosts, func(rented string) bool {
		return host == rented || strings.HasSuffix(host, "."+rented)
	})
}

// nameKey is the same for a station that is listed once per quality.
func nameKey(name string) string {
	key := symbolPattern.ReplaceAllString(qualityPattern.ReplaceAllString(name, ""), "")
	if key == "" {
		key = strings.TrimSpace(name)
	}
	return strings.ToLower(key)
}
