// Package lavalink finds songs and fetches their audio through a Lavalink
// server with the youtube-source plugin.
package lavalink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/maya-kernel/reedwing/internal/song"
)

// Catalogue is where Lavalink searches.
type Catalogue string

const (
	YouTubeMusic Catalogue = "ytmsearch"
	YouTube      Catalogue = "ytsearch"
)

// MaxAudioBytes is where the youtube-source plugin stops sending, however long the
// song is. That is about ten minutes of music.
const MaxAudioBytes = 11_862_016

const maxSearchBytes = 4 << 20

// Client talks to one Lavalink server.
type Client struct {
	baseURL  string
	password string
	http     *http.Client
}

// ErrNoAnswer means Lavalink works, but got nothing out of YouTube.
var ErrNoAnswer = errors.New("YouTube didn't answer Lavalink's search")

// New makes a client. Time limits come from each call's context.
func New(baseURL, password string) *Client {
	return &Client{baseURL: baseURL, password: password, http: &http.Client{}}
}

type searchReply struct {
	LoadType string          `json:"loadType"`
	Data     json.RawMessage `json:"data"`
}

type searchTrack struct {
	Info struct {
		Identifier string `json:"identifier"`
		Title      string `json:"title"`
		Author     string `json:"author"`
		Length     int64  `json:"length"`
		IsStream   bool   `json:"isStream"`
	} `json:"info"`
}

// Search returns the songs found, best first. Finding none is not an error.
func (client *Client) Search(ctx context.Context, catalogue Catalogue, text string) ([]song.Candidate, error) {
	identifier := url.QueryEscape(string(catalogue) + ":" + onOneLine(text))
	response, err := client.get(ctx, "/v4/loadtracks?identifier="+identifier)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	var reply searchReply
	if err := json.NewDecoder(io.LimitReader(response.Body, maxSearchBytes)).Decode(&reply); err != nil {
		return nil, fmt.Errorf("read the search reply: %w", err)
	}

	switch reply.LoadType {
	case "empty":
		return nil, nil
	case "search":
		return candidatesFrom(reply.Data)
	default:
		return nil, fmt.Errorf("%w: %q", ErrNoAnswer, reply.LoadType)
	}
}

// onOneLine keeps a search from adding lines of its own to Lavalink's log, which is
// where the code for signing in is read.
func onOneLine(text string) string {
	return strings.Map(func(letter rune) rune {
		if unicode.IsControl(letter) {
			return ' '
		}
		return letter
	}, text)
}

// Ping reports why Lavalink can't be used, or nil when it answers.
func (client *Client) Ping(ctx context.Context) error {
	response, err := client.get(ctx, "/version")
	if err != nil {
		return err
	}
	return response.Body.Close()
}

// OpenAudio starts fetching a video's audio. The size is -1 when unknown.
func (client *Client) OpenAudio(ctx context.Context, videoID string) (io.ReadCloser, int64, error) {
	response, err := client.get(ctx, "/youtube/stream/"+url.PathEscape(videoID))
	if err != nil {
		return nil, 0, err
	}
	return response.Body, response.ContentLength, nil
}

func (client *Client) get(ctx context.Context, path string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, client.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", client.password)

	response, err := client.http.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("lavalink answered %d", response.StatusCode)
	}
	return response, nil
}

func candidatesFrom(data json.RawMessage) ([]song.Candidate, error) {
	var tracks []searchTrack
	if err := json.Unmarshal(data, &tracks); err != nil {
		return nil, fmt.Errorf("read the songs found: %w", err)
	}

	var candidates []song.Candidate
	for _, track := range tracks {
		id := song.IDFromVideo(track.Info.Identifier)
		if _, isVideo := song.VideoFromID(id); !isVideo || track.Info.IsStream {
			continue
		}

		candidates = append(candidates, song.Candidate{
			ID:         id,
			Title:      track.Info.Title,
			Artist:     track.Info.Author,
			DurationMs: track.Info.Length,
		})
	}
	return candidates, nil
}
