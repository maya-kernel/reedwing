// Package stations finds live radio stations on Radio Browser, a public directory, and
// passes on what they send.
package stations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/maya-kernel/reedwing/internal/hls"
	"github.com/maya-kernel/reedwing/internal/kept"
	"github.com/maya-kernel/reedwing/internal/music"
)

const (
	defaultAddress = "https://all.api.radio-browser.info"
	userAgent      = "music-addon"

	idPrefix = "st-"
	maxNamed = 60
	// Enough of a country for a player to sort by language or music.
	maxInCountry = 400
	// The directory's own order is by clicks alone; see rank.
	maxRanked    = 1000
	maxTags      = 12
	maxLanguages = 3
	listsLast    = time.Hour

	answerTimeout  = 10 * time.Second
	maxAnswers     = 200
	maxAnswerBytes = 8 << 20
)

// ErrNotFound means there is no such station.
var ErrNotFound = errors.New("there is no such station")

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// Every player can play these as one endless file.
var playableCodecs = map[string]bool{"MP3": true, "AAC": true, "AAC+": true}

// The directory often can't tell for a station that sends pieces.
const (
	unknownCodec = "UNKNOWN"
	pictureCodec = ",H.264"
)

// Client is safe for concurrent use.
type Client struct {
	address string
	http    *http.Client
	// radio only connects to public addresses.
	radio *http.Client
	lists *kept.Answers[[]music.Station]
}

// New makes a client.
func New() *Client {
	return newClient(defaultAddress, publicOnly())
}

func newClient(address string, radio *http.Client) *Client {
	return &Client{
		address: address,
		http:    &http.Client{Timeout: answerTimeout},
		radio:   radio,
		lists:   kept.New[[]music.Station](listsLast, answerTimeout, maxAnswers),
	}
}

type entry struct {
	UUID        string `json:"stationuuid"`
	Name        string `json:"name"`
	URL         string `json:"url_resolved"`
	Codec       string `json:"codec"`
	IsHLS       int    `json:"hls"`
	Favicon     string `json:"favicon"`
	CountryCode string `json:"countrycode"`
	Languages   string `json:"language"`
	Tags        string `json:"tags"`
	Clicks      int    `json:"clickcount"`
}

// Find returns stations with a name like text, or a country's most popular ones when
// there is no text. Popular broadcasters come first.
func (client *Client) Find(ctx context.Context, text, country string) ([]music.Station, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	return client.lists.Get(ctx, text+"\n"+country, func(ctx context.Context) ([]music.Station, error) {
		wishes := url.Values{
			"order":      {"clickcount"},
			"reverse":    {"true"},
			"hidebroken": {"true"},
			"limit":      {strconv.Itoa(maxRanked)},
		}
		limit := maxInCountry
		if text != "" {
			wishes.Set("name", text)
			limit = maxNamed
		} else if country != "" {
			wishes.Set("countrycode", country)
		}

		var entries []entry
		if err := client.ask(ctx, "/json/stations/search?"+wishes.Encode(), &entries); err != nil {
			return nil, err
		}
		return stationsFrom(rank(entries), limit), nil
	})
}

func stationsFrom(entries []entry, limit int) []music.Station {
	stations := []music.Station{}
	seen := map[string]bool{}
	for _, entry := range entries {
		key := nameKey(entry.Name)
		if key == "" || seen[key] || seen[entry.URL] || !isPlayable(entry) || !uuidPattern.MatchString(entry.UUID) {
			continue
		}
		seen[key], seen[entry.URL] = true, true
		stations = append(stations, music.Station{
			ID:         idPrefix + entry.UUID,
			Name:       tidyName(entry.Name),
			Country:    entry.CountryCode,
			Languages:  firstOf(entry.Languages, maxLanguages),
			Tags:       firstOf(entry.Tags, maxTags),
			ArtworkURL: pictureFrom(entry.Favicon),
		})
		if len(stations) == limit {
			break
		}
	}
	return stations
}

func isPlayable(entry entry) bool {
	if entry.IsHLS == 0 {
		return playableCodecs[entry.Codec]
	}
	codec := strings.TrimSuffix(entry.Codec, pictureCodec)
	return playableCodecs[codec] || codec == unknownCodec
}

// firstOf reads a list written with commas.
func firstOf(list string, limit int) []string {
	var words []string
	for word := range strings.SplitSeq(list, ",") {
		if word = strings.TrimSpace(word); word != "" && len(words) < limit {
			words = append(words, word)
		}
	}
	return words
}

func pictureFrom(address string) string {
	if strings.HasPrefix(address, "https://") {
		return address
	}
	return ""
}

// UUIDFromID returns what Radio Browser calls a station. Ids come back from clients, so
// anything that isn't exactly one is refused.
func UUIDFromID(id string) (string, bool) {
	uuid, hasPrefix := strings.CutPrefix(id, idPrefix)
	return uuid, hasPrefix && uuidPattern.MatchString(uuid)
}

// Broadcast is what a station is sending. It has no end.
type Broadcast struct {
	io.ReadCloser
	ContentType string
}

// Open starts listening to a station. Radio Browser counts it, which is how it knows
// what is popular.
func (client *Client) Open(ctx context.Context, uuid string) (Broadcast, error) {
	var station struct {
		URL string `json:"url"`
	}
	if err := client.ask(ctx, "/json/url/"+uuid, &station); err != nil {
		return Broadcast{}, err
	}
	if station.URL == "" {
		return Broadcast{}, ErrNotFound
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, station.URL, nil)
	if err != nil {
		return Broadcast{}, err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.radio.Do(request)
	if err != nil {
		return Broadcast{}, err
	}
	if response.StatusCode == http.StatusOK && isPlaylist(response) {
		response.Body.Close()
		return client.openPieces(ctx, station.URL)
	}
	contentType, isAudio := audioType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK || !isAudio {
		response.Body.Close()
		return Broadcast{}, fmt.Errorf("the station answered %d with %q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	return Broadcast{ReadCloser: response.Body, ContentType: contentType}, nil
}

func (client *Client) openPieces(ctx context.Context, address string) (Broadcast, error) {
	stream, err := hls.Open(ctx, client.radio, userAgent, address)
	if err != nil {
		return Broadcast{}, err
	}
	return Broadcast{ReadCloser: stream, ContentType: stream.ContentType}, nil
}

// isPlaylist goes by the name too, as some stations call their playlist plain text.
func isPlaylist(response *http.Response) bool {
	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	return strings.Contains(contentType, "mpegurl") || strings.HasSuffix(response.Request.URL.Path, ".m3u8")
}

// audioType tidies the many names stations use for two formats.
func audioType(contentType string) (string, bool) {
	name, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	switch strings.TrimSpace(name) {
	case "audio/mpeg", "audio/mp3", "audio/x-mpeg":
		return "audio/mpeg", true
	case "audio/aac", "audio/aacp", "audio/x-aac":
		return "audio/aac", true
	}
	return "", false
}

func (client *Client) ask(ctx context.Context, path string, answer any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, client.address+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Radio Browser answered %d", response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswerBytes)).Decode(answer); err != nil {
		return fmt.Errorf("read Radio Browser's answer: %w", err)
	}
	return nil
}
