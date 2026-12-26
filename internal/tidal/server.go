package tidal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	questionTimeout = 15 * time.Second
	manyTracks      = 15

	losslessQuality = "LOSSLESS"
	wholeSong       = "FULL"
)

var (
	// errRefused means the account can't have this song in lossless.
	errRefused = errors.New("Tidal refused the song")
	// errTooMany means Tidal wants to be asked less.
	errTooMany = errors.New("Tidal was asked too much")
)

// server is hifi-api. Accounts that ask for a lot at once get blocked, so it gets one
// question at a time.
type server struct {
	address string
	http    *http.Client
	turn    chan struct{}
}

func newServer(address string) *server {
	return &server{address: address, http: &http.Client{Timeout: questionTimeout}, turn: make(chan struct{}, 1)}
}

// track is a recording Tidal has.
type track struct {
	ID              int64  `json:"id"`
	Title           string `json:"title"`
	Version         string `json:"version"`
	DurationSeconds int64  `json:"duration"`
	IsExplicit      bool   `json:"explicit"`
	AllowStreaming  bool   `json:"allowStreaming"`
	StreamReady     bool   `json:"streamReady"`
	AudioQuality    string `json:"audioQuality"`
	Artists         []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Album struct {
		Title string `json:"title"`
	} `json:"album"`
}

func (server *server) search(ctx context.Context, text string) ([]track, error) {
	var answer struct {
		Items []track `json:"items"`
	}
	question := url.Values{"s": {text}, "limit": {strconv.Itoa(manyTracks)}}
	err := server.ask(ctx, "/search/", question, &answer)
	return answer.Items, err
}

// manifest returns the list of a song's pieces. Tidal answers with a preview or a lesser
// quality when the account can't have the song in lossless.
func (server *server) manifest(ctx context.Context, trackID int64) (manifest, error) {
	var answer struct {
		Presentation string `json:"assetPresentation"`
		Quality      string `json:"audioQuality"`
		Kind         string `json:"manifestMimeType"`
		// Go reads the base64 text.
		Manifest []byte `json:"manifest"`
	}
	question := url.Values{"id": {strconv.FormatInt(trackID, 10)}, "quality": {losslessQuality}}
	if err := server.ask(ctx, "/track/", question, &answer); err != nil {
		return manifest{}, err
	}
	if answer.Presentation != wholeSong || answer.Quality != losslessQuality {
		return manifest{}, fmt.Errorf("%w: it gave %q in %q", errRefused, answer.Presentation, answer.Quality)
	}
	if answer.Kind != manifestKind {
		return manifest{}, fmt.Errorf("Tidal sent an unknown kind of song: %q", answer.Kind)
	}
	return readManifest(answer.Manifest)
}

func (server *server) ask(ctx context.Context, path string, question url.Values, answer any) error {
	select {
	case server.turn <- struct{}{}:
		defer func() { <-server.turn }()
	case <-ctx.Done():
		return ctx.Err()
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.address+path+"?"+question.Encode(), nil)
	if err != nil {
		return err
	}
	response, err := server.http.Do(request)
	if err != nil {
		// Without the address, which says what someone listens to.
		return fmt.Errorf("ask hifi-api: %w", errors.Unwrap(err))
	}
	defer response.Body.Close()
	if err := problemIn(response.StatusCode); err != nil {
		return err
	}

	envelope := struct {
		Data any `json:"data"`
	}{answer}
	if err := json.NewDecoder(http.MaxBytesReader(nil, response.Body, maxAnswerBytes)).Decode(&envelope); err != nil {
		return fmt.Errorf("read hifi-api's answer: %w", err)
	}
	return nil
}

func problemIn(status int) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden:
		return fmt.Errorf("%w: hifi-api answered %d", errRefused, status)
	case http.StatusTooManyRequests:
		return errTooMany
	default:
		return fmt.Errorf("hifi-api answered %d", status)
	}
}
