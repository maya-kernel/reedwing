package admin

import (
	"log/slog"
	"net/http"

	"github.com/maya-kernel/reedwing/internal/reply"
)

func (admin *admin) signInToTidal(writer http.ResponseWriter, request *http.Request) {
	if err := admin.options.Tidal.SignIn(request.Context()); err != nil {
		slog.Warn("could not start signing in to Tidal", "error", err)
		reply.Error(writer, http.StatusBadGateway, "no_address", "Tidal isn't answering. Try again in a few minutes.")
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (admin *admin) signOutOfTidal(writer http.ResponseWriter, request *http.Request) {
	if err := admin.options.Tidal.End(request.Context()); err != nil {
		slog.Warn("could not sign out of Tidal", "error", err)
		reply.Error(writer, http.StatusBadGateway, "not_signed_out", "That didn't work. Try again.")
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}
