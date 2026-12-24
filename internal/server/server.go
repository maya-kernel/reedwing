// Package server is the HTTP face of Reedwing. docs/API.md describes it.
package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	contractVersion = 1
	maxRequestBytes = 16 << 10
	matchTimeout    = 12 * time.Second
)

// Finder looks for songs.
type Finder interface {
	Find(ctx context.Context, query song.Query) ([]song.Candidate, error)
}

// Options configures the server.
type Options struct {
	Version string
	Key     string
	Finder  Finder
	Library *audio.Library
}

type server struct {
	options Options
	keyHash [sha256.Size]byte
}

// New returns the handler for every address Reedwing answers.
func New(options Options) http.Handler {
	server := &server{options: options, keyHash: sha256.Sum256([]byte(options.Key))}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", server.health)
	mux.HandleFunc("GET /manifest", server.manifest)
	mux.Handle("POST /v1/match", server.requireKey(server.match))
	mux.Handle("POST /v1/prepare/{id}", server.requireKey(server.prepare))
	mux.Handle("GET /v1/stream/{id}", server.requireKey(server.stream))
	return mux
}

func (server *server) health(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]bool{"ok": true})
}

func (server *server) manifest(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{
		"id":           "reedwing",
		"name":         "Reedwing",
		"version":      server.options.Version,
		"contract":     contractVersion,
		"capabilities": []string{"match", "prepare", "stream"},
	})
}

func (server *server) match(writer http.ResponseWriter, request *http.Request) {
	var query song.Query
	body := http.MaxBytesReader(writer, request.Body, maxRequestBytes)
	if err := json.NewDecoder(body).Decode(&query); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_body", "The request must be a JSON object describing a song.")
		return
	}
	if err := query.Validate(); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_song", err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(request.Context(), matchTimeout)
	defer cancel()
	candidates, err := server.options.Finder.Find(ctx, query)
	if err != nil {
		slog.Warn("could not search", "error", err)
		writeError(writer, http.StatusBadGateway, "search_failed", "The search isn't working right now.")
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"candidates": candidates})
}

func (server *server) prepare(writer http.ResponseWriter, request *http.Request) {
	videoID, isValid := song.VideoFromID(request.PathValue("id"))
	if !isValid {
		writeUnknownSong(writer)
		return
	}
	if err := server.options.Library.Prepare(videoID); err != nil {
		writePlaybackError(writer, err)
		return
	}
	writer.WriteHeader(http.StatusAccepted)
}

func (server *server) stream(writer http.ResponseWriter, request *http.Request) {
	videoID, isValid := song.VideoFromID(request.PathValue("id"))
	if !isValid {
		writeUnknownSong(writer)
		return
	}

	stream, err := server.options.Library.Play(request.Context(), videoID)
	if request.Context().Err() != nil && err != nil {
		return
	}
	if err != nil {
		writePlaybackError(writer, err)
		return
	}
	defer stream.Close()

	headers := writer.Header()
	headers.Set("Content-Type", stream.ContentType)
	headers.Set("ETag", `"`+stream.Version+`"`)
	headers.Set("Cache-Control", "private, no-store")
	http.ServeContent(writer, request, "", time.Time{}, stream)
}

// requireKey accepts the key as a header, or in the address for media players
// that can't send headers.
func (server *server) requireKey(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		key, isBearer := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
		if !isBearer {
			key = request.URL.Query().Get("access_token")
		}

		given := sha256.Sum256([]byte(key))
		if subtle.ConstantTimeCompare(given[:], server.keyHash[:]) != 1 {
			writeError(writer, http.StatusUnauthorized, "unauthorized", "The key is missing or wrong.")
			return
		}
		next(writer, request)
	})
}

func writePlaybackError(writer http.ResponseWriter, err error) {
	if errors.Is(err, audio.ErrBusy) {
		writer.Header().Set("Retry-After", "5")
		writeError(writer, http.StatusServiceUnavailable, "busy", "Too many songs are loading. Try again shortly.")
		return
	}
	writeError(writer, http.StatusBadGateway, "playback_failed", "This song can't be played right now.")
}

func writeUnknownSong(writer http.ResponseWriter) {
	writeError(writer, http.StatusNotFound, "not_found", "There is no song with this id.")
}

func writeError(writer http.ResponseWriter, status int, code, message string) {
	writeJSON(writer, status, map[string]string{"code": code, "message": message})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		slog.Debug("the client left before the answer was sent", "error", err)
	}
}
