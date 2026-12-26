package ytmusic

import (
	"context"
	"strings"
)

const lyricsPrefix = "MPLY"

// Lyrics returns the words of the song in a video, and who supplied them.
func (client *Client) Lyrics(ctx context.Context, videoID string) (text, source string, err error) {
	queue, err := client.askForQueue(ctx, videoID, "")
	if err != nil {
		return "", "", err
	}
	page := ""
	for _, id := range queue.first("watchNextTabbedResultsRenderer").at("tabs").all("browseId") {
		if strings.HasPrefix(id.string(), lyricsPrefix) {
			page = id.string()
		}
	}
	if page == "" {
		return "", "", ErrNotFound
	}

	answer, err := client.browse(ctx, place{}, page, "")
	if err != nil {
		return "", "", err
	}
	shelf := answer.first("musicDescriptionShelfRenderer")
	text = shelf.at("description").text()
	if text == "" {
		return "", "", ErrNotFound
	}
	return text, strings.TrimPrefix(shelf.at("footer").text(), "Source: "), nil
}
