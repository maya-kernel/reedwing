// Package server is the HTTP face of Reedwing. docs/API.md describes it.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/pages"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/song"
	"github.com/maya-kernel/reedwing/internal/throttle"
)

const (
	contractVersion = 1
	matchTimeout    = 12 * time.Second

	maxWrongCodes   = 20
	wrongCodePeriod = time.Minute
)

// Finder looks for songs.
type Finder interface {
	Find(ctx context.Context, query song.Query, places song.Places) ([]song.Candidate, error)
}

// Options configures the server.
type Options struct {
	Version   string
	Links     *links.Store
	Listeners *listeners.Listeners
	Finder    Finder
	Library   *audio.Library
}

type server struct {
	options    Options
	wrongCodes *throttle.Throttle
}

// New returns the handler for every address the public can use.
func New(options Options) http.Handler {
	server := &server{options: options, wrongCodes: throttle.New(maxWrongCodes, wrongCodePeriod)}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", server.health)
	mux.HandleFunc("GET /manifest", server.manifest)
	mux.Handle("POST /v1/match", server.requireLink(server.match))
	mux.Handle("POST /v1/prepare/{id}", server.requireLink(server.prepare))
	mux.Handle("GET /v1/stream/{id}", server.requireLink(server.stream))

	mux.HandleFunc("GET /{$}", pages.Public)
	mux.HandleFunc("GET /{key}/manifest.json", server.openLink)
	mux.HandleFunc("POST /links", server.createLink)
	mux.Handle("GET /links/mine", server.requireLink(server.showLink))
	mux.Handle("PUT /links/mine", server.requireLink(server.updateLink))
	pages.AddAssets(mux)
	return mux
}

func (server *server) health(writer http.ResponseWriter, _ *http.Request) {
	reply.JSON(writer, http.StatusOK, map[string]bool{"ok": true})
}

func (server *server) manifest(writer http.ResponseWriter, _ *http.Request) {
	reply.JSON(writer, http.StatusOK, map[string]any{
		"id":           "reedwing",
		"name":         "Reedwing",
		"version":      server.options.Version,
		"contract":     contractVersion,
		"capabilities": []string{"match", "prepare", "stream"},
	})
}

func (server *server) match(writer http.ResponseWriter, request *http.Request, link links.Link) {
	var query song.Query
	if !reply.Read(writer, request, &query) {
		return
	}
	if err := query.Validate(); err != nil {
		reply.Error(writer, http.StatusBadRequest, "invalid_song", err.Error())
		return
	}

	server.markUsed(link)
	ctx, cancel := context.WithTimeout(request.Context(), matchTimeout)
	defer cancel()
	candidates, err := server.options.Finder.Find(ctx, query, link.Choices.Places)
	if err != nil {
		slog.Warn("could not search", "error", err)
		reply.Error(writer, http.StatusBadGateway, "search_failed", "The search isn't working right now.")
		return
	}
	reply.JSON(writer, http.StatusOK, map[string]any{"candidates": candidates})
}

func (server *server) prepare(writer http.ResponseWriter, request *http.Request, link links.Link) {
	videoID, isValid := song.VideoFromID(request.PathValue("id"))
	if !isValid {
		writeUnknownSong(writer)
		return
	}
	if err := server.options.Library.Prepare(videoID, link.Choices.Sound); err != nil {
		writePlaybackError(writer, err)
		return
	}
	writer.WriteHeader(http.StatusAccepted)
}

func (server *server) stream(writer http.ResponseWriter, request *http.Request, link links.Link) {
	videoID, isValid := song.VideoFromID(request.PathValue("id"))
	if !isValid {
		writeUnknownSong(writer)
		return
	}

	ctx, done, isAllowed := server.options.Listeners.Start(request.Context(), link.ID)
	if !isAllowed {
		writeBusy(writer, "Too many people are listening right now. Try again later.")
		return
	}
	defer done()

	server.markUsed(link)
	stream, err := server.options.Library.Play(ctx, videoID, link.Choices.Sound)
	if ctx.Err() != nil && err != nil {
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

func (server *server) markUsed(link links.Link) {
	if err := server.options.Links.MarkUsed(link); err != nil {
		slog.Warn("could not note that a link was used", "error", err)
	}
}

type linkHandler func(writer http.ResponseWriter, request *http.Request, link links.Link)

// requireLink accepts the link's key as a header, or in the address for media players
// that can't send headers.
func (server *server) requireLink(next linkHandler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		key, isBearer := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
		if !isBearer {
			key = request.URL.Query().Get("access_token")
		}

		link, err := server.options.Links.Find(key)
		if err != nil {
			writeUnauthorized(writer)
			return
		}
		next(writer, request, link)
	})
}

func writePlaybackError(writer http.ResponseWriter, err error) {
	if errors.Is(err, audio.ErrBusy) {
		writeBusy(writer, "Too many songs are loading. Try again shortly.")
		return
	}
	reply.Error(writer, http.StatusBadGateway, "playback_failed", "This song can't be played right now.")
}

func writeUnknownSong(writer http.ResponseWriter) {
	reply.Error(writer, http.StatusNotFound, "not_found", "There is no song with this id.")
}

func writeUnauthorized(writer http.ResponseWriter) {
	reply.Error(writer, http.StatusUnauthorized, "unauthorized", "The key is missing or wrong.")
}

func writeBusy(writer http.ResponseWriter, message string) {
	writer.Header().Set("Retry-After", "5")
	reply.Error(writer, http.StatusServiceUnavailable, "busy", message)
}
