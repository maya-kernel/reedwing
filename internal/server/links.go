package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/pages"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/song"
)

type linkDetails struct {
	Name    string       `json:"name"`
	Choices song.Choices `json:"choices"`
}

// openLink answers a player with the manifest, and a person with the page where the
// link's choices can be changed.
func (server *server) openLink(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Vary", "Accept")
	if strings.Contains(request.Header.Get("Accept"), "text/html") {
		pages.Public(writer, request)
		return
	}
	if _, err := server.options.Links.Find(request.PathValue("key")); err != nil {
		writeUnauthorized(writer)
		return
	}
	server.manifest(writer, request)
}

func (server *server) createLink(writer http.ResponseWriter, request *http.Request) {
	var wanted struct {
		Code string `json:"code"`
		linkDetails
	}
	if !reply.Read(writer, request, &wanted) {
		return
	}
	if server.wrongCodes.IsBlocked() {
		reply.Error(writer, http.StatusTooManyRequests, "slow_down", "Too many wrong codes. Try again in a minute.")
		return
	}

	key, err := server.options.Links.Create(wanted.Code, wanted.Name, wanted.Choices)
	if errors.Is(err, links.ErrWrongCode) {
		server.wrongCodes.Mistake()
	}
	if err != nil {
		writeLinkError(writer, err)
		return
	}
	reply.JSON(writer, http.StatusCreated, map[string]string{"key": key})
}

func (server *server) showLink(writer http.ResponseWriter, _ *http.Request, link links.Link) {
	reply.JSON(writer, http.StatusOK, linkDetails{Name: link.Name, Choices: link.Choices})
}

func (server *server) updateLink(writer http.ResponseWriter, request *http.Request, link links.Link) {
	var wanted linkDetails
	if !reply.Read(writer, request, &wanted) {
		return
	}
	if err := server.options.Links.Update(link.ID, wanted.Name, wanted.Choices); err != nil {
		writeLinkError(writer, err)
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

func writeLinkError(writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, links.ErrWrongCode):
		reply.Error(writer, http.StatusForbidden, "wrong_code", "This code is wrong, used or too old.")
	case errors.Is(err, links.ErrName):
		reply.Error(writer, http.StatusBadRequest, "invalid_name", "Use a name of 1 to 40 characters.")
	case errors.Is(err, links.ErrFull):
		reply.Error(writer, http.StatusConflict, "full", "There are too many links. Ask your host to remove one.")
	case errors.Is(err, song.ErrChoice):
		reply.Error(writer, http.StatusBadRequest, "invalid_choices", "One of the choices doesn't exist.")
	default:
		slog.Error("could not save a link", "error", err)
		reply.Error(writer, http.StatusInternalServerError, "not_saved", "That didn't work. Try again.")
	}
}
