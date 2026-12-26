package server

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/music"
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
	link, err := server.options.Links.Find(request.PathValue("key"))
	if err != nil {
		writeUnauthorized(writer)
		return
	}
	server.writeManifest(writer, server.usable(link))
}

// showLink also says what there is to choose from: the host may have switched things off.
func (server *server) showLink(writer http.ResponseWriter, _ *http.Request, link links.Link) {
	reply.JSON(writer, http.StatusOK, struct {
		linkDetails
		Abilities   []ability.Ability `json:"abilities"`
		Languages   []music.Language  `json:"languages"`
		HasLossless bool              `json:"hasLossless"`
	}{
		linkDetails: linkDetails{Name: link.Name, Choices: link.Choices},
		Abilities:   server.granted(link),
		Languages:   music.Languages(),
		HasLossless: link.HasLossless,
	})
}

// granted returns what the host lets a link use.
func (server *server) granted(link links.Link) []ability.Ability {
	return ability.Granted(server.options.Settings.Current().AbilitiesOff, link.Exceptions)
}

// usable returns what is left once the listener's own choices count too.
func (server *server) usable(link links.Link) []ability.Ability {
	return ability.Without(server.granted(link), func(ability ability.Ability) bool {
		return slices.Contains(link.Choices.AbilitiesOff, ability)
	})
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
	case errors.Is(err, links.ErrName):
		reply.Error(writer, http.StatusBadRequest, "invalid_name", "Use a name of 1 to 40 characters.")
	case errors.Is(err, song.ErrChoice):
		reply.Error(writer, http.StatusBadRequest, "invalid_choices", "One of the choices doesn't exist.")
	default:
		slog.Error("could not save a link", "error", err)
		reply.Error(writer, http.StatusInternalServerError, "not_saved", "That didn't work. Try again.")
	}
}
