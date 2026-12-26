package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/skips"
	"github.com/maya-kernel/reedwing/internal/song"
	"github.com/maya-kernel/reedwing/internal/stations"
)

// About half a second of radio, so what arrives is passed on quickly.
const broadcastPieceBytes = 8 << 10

func (server *server) addPlaybackRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/prepare/{id}", server.requireLink(server.prepare))
	mux.Handle("GET /v1/stream/{id}", server.requireLink(server.stream))
	mux.Handle("GET /v1/download/{id}", server.requireLink(server.requireAbility(ability.Download, server.download)))
	mux.Handle("GET /v1/skips/{id}", server.requireLink(server.requireAbility(ability.Skips, server.skips)))
}

func (server *server) prepare(writer http.ResponseWriter, request *http.Request, link links.Link) {
	address, isValid := song.AddressFromID(request.PathValue("id"))
	if !isValid {
		writeUnknownSong(writer)
		return
	}
	if err := server.options.Library.Prepare(address, link.Sound()); err != nil {
		writePlaybackError(writer, err)
		return
	}
	writer.WriteHeader(http.StatusAccepted)
}

func (server *server) stream(writer http.ResponseWriter, request *http.Request, link links.Link) {
	if station, isStation := stations.UUIDFromID(request.PathValue("id")); isStation {
		server.requireAbility(ability.Stations, func(writer http.ResponseWriter, request *http.Request, link links.Link) {
			server.broadcast(writer, request, link, station)
		})(writer, request, link)
		return
	}
	server.sendSong(writer, request, link, link.Sound(), server.options.Library.Play)
}

// download never gives a lossless copy: that sound comes from an account that is only for
// listening.
func (server *server) download(writer http.ResponseWriter, request *http.Request, link links.Link) {
	server.sendSong(writer, request, link, link.Choices.Sound, server.options.Library.Download)
}

func (server *server) sendSong(
	writer http.ResponseWriter, request *http.Request, link links.Link, sound song.Sound,
	open func(ctx context.Context, address song.Address, sound song.Sound) (*audio.Stream, error),
) {
	address, isValid := song.AddressFromID(request.PathValue("id"))
	if !isValid {
		writeUnknownSong(writer)
		return
	}
	ctx, done, isAllowed := server.startListening(writer, request, link)
	if !isAllowed {
		return
	}
	defer done()

	stream, err := open(ctx, address, sound)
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

// broadcast passes on a live station for as long as somebody listens.
func (server *server) broadcast(writer http.ResponseWriter, request *http.Request, link links.Link, uuid string) {
	ctx, done, isAllowed := server.startListening(writer, request, link)
	if !isAllowed {
		return
	}
	defer done()

	station, err := server.options.Stations.Open(ctx, uuid)
	if errors.Is(err, stations.ErrNotFound) {
		writeUnknownSong(writer)
		return
	}
	if err != nil {
		slog.Warn("could not open a station", "station", uuid, "error", err)
		reply.Error(writer, http.StatusBadGateway, "playback_failed", "This station doesn't answer right now.")
		return
	}
	defer station.Close()

	writer.Header().Set("Content-Type", station.ContentType)
	writer.Header().Set("Cache-Control", "no-store")
	writer.Header().Set("Accept-Ranges", "none")
	controller := http.NewResponseController(writer)
	piece := make([]byte, broadcastPieceBytes)
	for {
		count, readErr := io.ReadAtLeast(station, piece, len(piece))
		if _, err := writer.Write(piece[:count]); err != nil || controller.Flush() != nil || readErr != nil {
			return
		}
	}
}

// startListening answers for itself when too many people listen already.
func (server *server) startListening(
	writer http.ResponseWriter, request *http.Request, link links.Link,
) (context.Context, func(), bool) {
	ctx, done, isAllowed := server.options.Listeners.Start(request.Context(), link.ID)
	if !isAllowed {
		writeBusy(writer, "Too many people are listening right now. Try again later.")
		return nil, nil, false
	}
	server.markUsed(link)
	return ctx, done, true
}

// skips answers for songs from elsewhere too: they have nothing marked. Neither has the
// lossless song that plays in place of a video.
func (server *server) skips(writer http.ResponseWriter, request *http.Request, link links.Link) {
	id := request.PathValue("id")
	if _, isValid := song.AddressFromID(id); !isValid {
		writeUnknownSong(writer)
		return
	}
	found := []skips.Skip{}
	var err error
	videoID, isVideo := song.VideoFromID(id)
	if isVideo && !server.playsSongOf(request.Context(), videoID, link) {
		found, err = server.options.Skips.Of(request.Context(), videoID)
	}
	answer(writer, map[string]any{"skips": found}, err)
}

func (server *server) playsSongOf(ctx context.Context, videoID string, link links.Link) bool {
	return link.Sound() == song.LosslessSound && server.options.Lossless.PlaysSongOf(ctx, videoID)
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
