package ytmusic

import (
	"regexp"
	"strings"
)

// Large enough for a page's header, small enough for a list.
const pictureSize = "544"

var (
	squareSizePattern = regexp.MustCompile(`=w\d+-h\d+`)
	sideSizePattern   = regexp.MustCompile(`=s\d+$`)
)

// pictureFrom returns the address of the largest picture. Google's picture server makes
// any size, named at the end of the address.
func pictureFrom(part node) string {
	address := part.first("thumbnails").at(-1, "url").string()
	if strings.HasPrefix(address, "//") {
		address = "https:" + address
	}
	if !strings.HasPrefix(address, "https://") {
		return ""
	}
	address = squareSizePattern.ReplaceAllString(address, "=w"+pictureSize+"-h"+pictureSize)
	return sideSizePattern.ReplaceAllString(address, "=s"+pictureSize)
}
