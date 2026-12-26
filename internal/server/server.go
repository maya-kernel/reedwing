// Package server is the HTTP face of Reedwing. docs/API.md describes it.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/catalogue"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/pages"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/settings"
	"github.com/maya-kernel/reedwing/internal/skips"
	"github.com/maya-kernel/reedwing/internal/song"
	"github.com/maya-kernel/reedwing/internal/stations"
)

const (
	contractVersion = 1
	matchTimeout    = 12 * time.Second
)

// Finder looks for songs.
type Finder interface {
	Find(ctx context.Context, query song.Query, places song.Places) ([]song.Candidate, error)
}

// Lossless knows which videos play as something else for those allowed lossless.
type Lossless interface {
	PlaysSongOf(ctx context.Context, videoID string) bool
}

// Options configures the server.
type Options struct {
	Version   string
	Links     *links.Store
	Listeners *listeners.Listeners
	Settings  *settings.Store
	Finder    Finder
	Library   *audio.Library
	Catalogue *catalogue.Catalogue
	Skips     *skips.Client
	Lossless  Lossless
	Stations  *stations.Client
}

type server struct {
	options Options
}

// AddRoutes serves what players use, and the page where people make their link.
func AddRoutes(mux *http.ServeMux, options Options) {
	server := &server{options: options}

	mux.HandleFunc("GET /health", server.health)
	mux.HandleFunc("GET /manifest", server.manifest)
	mux.Handle("POST /v1/match", server.requireLink(server.match))
	server.addPlaybackRoutes(mux)
	server.addCatalogueRoutes(mux)

	mux.HandleFunc("GET /configure", pages.Public)
	mux.HandleFunc("GET /{key}/manifest.json", server.openLink)
	mux.Handle("GET /links/mine", server.requireLink(server.showLink))
	mux.Handle("PUT /links/mine", server.requireLink(server.updateLink))
}

func (server *server) health(writer http.ResponseWriter, _ *http.Request) {
	reply.JSON(writer, http.StatusOK, map[string]bool{"ok": true})
}

// manifest needs no key. One that comes along gets only what it may use.
func (server *server) manifest(writer http.ResponseWriter, request *http.Request) {
	abilities := ability.Granted(server.options.Settings.Current().AbilitiesOff, nil)
	if link, err := server.options.Links.Find(keyFrom(request)); err == nil {
		abilities = server.usable(link)
	}
	server.writeManifest(writer, abilities)
}

func (server *server) writeManifest(writer http.ResponseWriter, abilities []ability.Ability) {
	capabilities := []string{"match", "prepare", "stream"}
	for _, ability := range abilities {
		capabilities = append(capabilities, string(ability))
	}
	reply.JSON(writer, http.StatusOK, map[string]any{
		"id":           "reedwing",
		"name":         "Reedwing",
		"version":      server.options.Version,
		"contract":     contractVersion,
		"capabilities": capabilities,
		// Players keep the picture, so a new version gives it a new address.
		"logo": "/assets/logo.svg?v=" + server.options.Version,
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
		link, err := server.options.Links.Find(keyFrom(request))
		if err != nil {
			writeUnauthorized(writer)
			return
		}
		next(writer, request, link)
	})
}

func keyFrom(request *http.Request) string {
	if key, isBearer := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer "); isBearer {
		return key
	}
	return request.URL.Query().Get("access_token")
}

func writeUnauthorized(writer http.ResponseWriter) {
	reply.Error(writer, http.StatusUnauthorized, "unauthorized", "The key is missing, wrong or switched off.")
}

func writeBusy(writer http.ResponseWriter, message string) {
	writer.Header().Set("Retry-After", "5")
	reply.Error(writer, http.StatusServiceUnavailable, "busy", message)
}
