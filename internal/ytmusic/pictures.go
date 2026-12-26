package ytmusic

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	// Google's picture server makes any size, named at the end of the address. This is a
	// square cut around what matters, large enough to fill a screen's height.
	squareSize = "=s1200-p-l90-rj"

	defaultStills = "https://i.ytimg.com"
	stillPath     = "/vi/"
	// The largest still, 1280 x 720. Videos of a low quality don't have it.
	largeStill = "/hq720.jpg"
)

// pictureFrom returns the address of the best version of a picture.
func pictureFrom(part node) string {
	address := part.first("thumbnails").at(-1, "url").string()
	if strings.HasPrefix(address, "//") {
		address = "https:" + address
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" {
		return ""
	}

	size := strings.LastIndex(address, "=")
	if isResizable(parsed.Host) && size > 0 {
		return address[:size] + squareSize
	}
	if IsStill(address) && strings.HasSuffix(parsed.Path, largeStill) {
		// What follows the path makes the still smaller.
		return defaultStills + parsed.Path
	}
	return address
}

func isResizable(host string) bool {
	return strings.HasSuffix(host, ".googleusercontent.com") || strings.HasSuffix(host, ".ggpht.com")
}

// IsStill says whether a picture is a frame of a video instead of a cover.
func IsStill(address string) bool {
	return stillVideo(address) != ""
}

// LargeStill returns the largest version of a still, or nothing when the video has none.
func (client *Client) LargeStill(ctx context.Context, still string) (string, error) {
	videoID := stillVideo(still)
	if videoID == "" {
		return "", nil
	}
	address := client.stills + stillPath + videoID + largeStill
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, address, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", userAgent)

	response, err := client.http.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
		return address, nil
	case http.StatusNotFound:
		return "", nil
	default:
		return "", fmt.Errorf("the picture server answered %d", response.StatusCode)
	}
}

// stillVideo returns the id of the video a still is from, or nothing for other pictures.
func stillVideo(address string) string {
	path, isStill := strings.CutPrefix(address, defaultStills+stillPath)
	if !isStill {
		return ""
	}
	videoID, _, _ := strings.Cut(path, "/")
	if _, isVideo := song.VideoFromID(song.IDFromVideo(videoID)); !isVideo {
		return ""
	}
	return videoID
}
