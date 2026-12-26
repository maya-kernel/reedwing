// Package ytmusic reads YouTube Music the way its own website does, without an account.
// The calls aren't an official service: each answer is read by one small part, and what
// a part doesn't recognise counts as nothing.
package ytmusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

const (
	defaultAddress = "https://music.youtube.com"
	clientName     = "WEB_REMIX"
	userAgent      = "music-addon"

	maxAnswerBytes = 16 << 20
	// Asked together. Everyone who listens shares these.
	maxQuestions = 6
	// YouTube refuses for longer when it is asked again and again.
	restAfterRefusal = 10 * time.Minute

	defaultCountry  = "US"
	defaultLanguage = "en"
)

var (
	// ErrRefused means YouTube answers nobody here for now.
	ErrRefused = errors.New("YouTube refuses to answer for now")
	// ErrNotFound means YouTube has no such thing, or keeps it private.
	ErrNotFound = errors.New("YouTube Music doesn't have this")
)

// Client is safe for concurrent use.
type Client struct {
	address string
	stills  string
	http    *http.Client
	slots   chan struct{}

	mutex        sync.Mutex
	restingUntil time.Time
}

// New makes a client. Time limits come from each call's context.
func New() *Client {
	client := At(defaultAddress)
	client.stills = defaultStills
	return client
}

// At makes a client that asks another address for everything, for tests.
func At(address string) *Client {
	return &Client{address: address, stills: address, http: &http.Client{}, slots: make(chan struct{}, maxQuestions)}
}

// place says for whom an answer is. The words in it are read, so nearly every question
// is asked in English.
type place struct {
	country  string
	language string
}

func (client *Client) ask(ctx context.Context, call string, from place, question map[string]any) (node, error) {
	select {
	case client.slots <- struct{}{}:
		defer func() { <-client.slots }()
	case <-ctx.Done():
		return node{}, ctx.Err()
	}
	// Checked last: YouTube may have refused another question during the wait.
	if client.isResting() {
		return node{}, ErrRefused
	}

	response, err := client.send(ctx, call, from, question)
	if err != nil {
		return node{}, err
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests, http.StatusForbidden:
		client.rest()
		return node{}, ErrRefused
	case http.StatusBadRequest, http.StatusNotFound:
		return node{}, ErrNotFound
	default:
		return node{}, fmt.Errorf("YouTube Music answered %d", response.StatusCode)
	}

	var answer map[string]any
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswerBytes)).Decode(&answer); err != nil {
		return node{}, fmt.Errorf("read YouTube Music's answer: %w", err)
	}
	return node{answer}, nil
}

func (client *Client) send(ctx context.Context, call string, from place, question map[string]any) (*http.Response, error) {
	body := map[string]any{"context": map[string]any{"client": map[string]string{
		"clientName":    clientName,
		"clientVersion": "1." + time.Now().UTC().Format("20060102") + ".01.00",
		"hl":            orDefault(from.language, defaultLanguage),
		"gl":            orDefault(from.country, defaultCountry),
	}}}
	for name, value := range question {
		body[name] = value
	}
	content, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	address := client.address + "/youtubei/v1/" + call + "?prettyPrint=false"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", defaultAddress)
	request.Header.Set("User-Agent", userAgent)
	return client.http.Do(request)
}

func (client *Client) browse(ctx context.Context, from place, id, parameters string) (node, error) {
	question := map[string]any{"browseId": id}
	if parameters != "" {
		question["params"] = parameters
	}
	return client.ask(ctx, "browse", from, question)
}

func (client *Client) isResting() bool {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	return time.Now().Before(client.restingUntil)
}

func (client *Client) rest() {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	client.restingUntil = time.Now().Add(restAfterRefusal)
	slog.Warn("YouTube Music refuses to answer, so it is left alone for a while", "until", client.restingUntil)
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
