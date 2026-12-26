// Package skips knows which parts of a music video aren't music. People mark them on
// SponsorBlock.
package skips

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/maya-kernel/reedwing/internal/kept"
)

const (
	defaultAddress = "https://sponsor.ajay.app"
	userAgent      = "music-addon"

	// SponsorBlock gets the start of the video id's hash, which fits many videos, so it
	// doesn't learn which one is playing.
	hashStartLength = 4
	notMusic        = "music_offtopic"

	answersLast    = 12 * time.Hour
	answerTimeout  = 8 * time.Second
	maxAnswers     = 500
	maxAnswerBytes = 4 << 20

	// Shorter parts aren't worth a jump.
	minSkipMs = 1000
)

// Skip is a part to jump over.
type Skip struct {
	StartMs int64 `json:"startMs"`
	EndMs   int64 `json:"endMs"`
}

// Client is safe for concurrent use.
type Client struct {
	address string
	http    *http.Client
	answers *kept.Answers[[]Skip]
}

// New makes a client.
func New() *Client {
	return newClient(defaultAddress)
}

func newClient(address string) *Client {
	return &Client{
		address: address,
		http:    &http.Client{},
		answers: kept.New[[]Skip](answersLast, answerTimeout, maxAnswers),
	}
}

// Of returns a video's parts to jump over, in order. Most videos have none.
func (client *Client) Of(ctx context.Context, videoID string) ([]Skip, error) {
	return client.answers.Get(ctx, videoID, func(ctx context.Context) ([]Skip, error) {
		return client.ask(ctx, videoID)
	})
}

type markedVideo struct {
	VideoID  string `json:"videoID"`
	Segments []struct {
		Seconds []float64 `json:"segment"`
	} `json:"segments"`
}

func (client *Client) ask(ctx context.Context, videoID string) ([]Skip, error) {
	hash := sha256.Sum256([]byte(videoID))
	address := client.address + "/api/skipSegments/" + hex.EncodeToString(hash[:])[:hashStartLength] +
		"?category=" + url.QueryEscape(notMusic) + "&actionType=skip"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	if response.StatusCode == http.StatusNotFound {
		return []Skip{}, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("SponsorBlock answered %d", response.StatusCode)
	}
	var videos []markedVideo
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswerBytes)).Decode(&videos); err != nil {
		return nil, fmt.Errorf("read SponsorBlock's answer: %w", err)
	}
	return skipsIn(videos, videoID), nil
}

func skipsIn(videos []markedVideo, videoID string) []Skip {
	found := []Skip{}
	for _, video := range videos {
		if video.VideoID != videoID {
			continue
		}
		for _, segment := range video.Segments {
			if len(segment.Seconds) != 2 {
				continue
			}
			skip := Skip{StartMs: int64(segment.Seconds[0] * 1000), EndMs: int64(segment.Seconds[1] * 1000)}
			if skip.StartMs >= 0 && skip.EndMs-skip.StartMs >= minSkipMs {
				found = append(found, skip)
			}
		}
	}
	return joined(found)
}

// joined puts parts in order and makes overlapping ones one.
func joined(skips []Skip) []Skip {
	slices.SortFunc(skips, func(first, second Skip) int { return cmp.Compare(first.StartMs, second.StartMs) })
	result := []Skip{}
	for _, skip := range skips {
		last := len(result) - 1
		if last >= 0 && skip.StartMs <= result[last].EndMs {
			result[last].EndMs = max(result[last].EndMs, skip.EndMs)
			continue
		}
		result = append(result, skip)
	}
	return result
}
