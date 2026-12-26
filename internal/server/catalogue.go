package server

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/catalogue"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

const maxSearchLength = 300

var (
	countryPattern  = regexp.MustCompile(`^[A-Z]{2}$`)
	languagePattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})?$`)
)

func (server *server) addCatalogueRoutes(mux *http.ServeMux) {
	handle := func(pattern string, needed ability.Ability, next linkHandler) {
		mux.Handle(pattern, server.requireLink(server.requireAbility(needed, next)))
	}

	handle("GET /v1/search", ability.Search, server.search)
	handle("GET /v1/suggest", ability.Search, server.suggest)
	handle("GET /v1/artists/{id}", ability.Pages, server.artist)
	handle("GET /v1/albums/{id}", ability.Pages, server.album)
	handle("GET /v1/playlists/{id}", ability.Pages, server.playlist)
	handle("POST /v1/radio", ability.Radio, server.radio)
	handle("GET /v1/home", ability.Home, server.home)
	handle("GET /v1/moods", ability.Moods, server.moods)
	handle("GET /v1/moods/{id}", ability.Moods, server.mood)
	handle("POST /v1/import", ability.Import, server.importPlaylist)
	handle("POST /v1/lyrics", ability.Lyrics, server.lyrics)
	handle("GET /v1/podcasts", ability.Podcasts, server.popularPodcasts)
	handle("GET /v1/podcasts/{id}", ability.Podcasts, server.podcast)
	handle("GET /v1/stations", ability.Stations, server.findStations)
}

func (server *server) requireAbility(needed ability.Ability, next linkHandler) linkHandler {
	return func(writer http.ResponseWriter, request *http.Request, link links.Link) {
		if !slices.Contains(server.usable(link), needed) {
			reply.Error(writer, http.StatusForbidden, "switched_off", "This is switched off for your key.")
			return
		}
		server.markUsed(link)
		next(writer, request, link)
	}
}

func (server *server) search(writer http.ResponseWriter, request *http.Request, link links.Link) {
	text, isText := searchText(writer, request)
	if !isText {
		return
	}
	kind := ytmusic.Kind(request.FormValue("kind"))
	if !ytmusic.IsKind(kind) {
		reply.Error(writer, http.StatusBadRequest, "invalid_kind", "There is nothing of this kind to search for.")
		return
	}

	found, err := server.options.Catalogue.Search(request.Context(), text, kind, country(request))
	if link.Choices.HideExplicit {
		found.Songs = music.WithoutExplicit(found.Songs)
		found.Videos = music.WithoutExplicit(found.Videos)
		found.Albums = music.AlbumsWithoutExplicit(found.Albums)
	}
	if !slices.Contains(server.usable(link), ability.Podcasts) {
		found.Podcasts = []music.Podcast{}
	}
	answer(writer, found, err)
}

func (server *server) suggest(writer http.ResponseWriter, request *http.Request, _ links.Link) {
	text, isText := searchText(writer, request)
	if !isText {
		return
	}
	suggestions, err := server.options.Catalogue.Suggest(request.Context(), text, country(request))
	answer(writer, map[string]any{"suggestions": suggestions}, err)
}

func (server *server) artist(writer http.ResponseWriter, request *http.Request, link links.Link) {
	id := request.PathValue("id")
	if !ytmusic.IsArtistID(id) {
		writeNotFound(writer)
		return
	}
	page, err := server.options.Catalogue.Artist(request.Context(), id, country(request))
	if link.Choices.HideExplicit {
		page.Songs = music.WithoutExplicit(page.Songs)
		page.Videos = music.WithoutExplicit(page.Videos)
		page.Albums = music.AlbumsWithoutExplicit(page.Albums)
		page.Singles = music.AlbumsWithoutExplicit(page.Singles)
	}
	answer(writer, page, err)
}

func (server *server) album(writer http.ResponseWriter, request *http.Request, link links.Link) {
	id := request.PathValue("id")
	if !ytmusic.IsAlbumID(id) {
		writeNotFound(writer)
		return
	}
	page, err := server.options.Catalogue.Album(request.Context(), id, country(request))
	page.Songs = allowed(page.Songs, link)
	answer(writer, page, err)
}

func (server *server) playlist(writer http.ResponseWriter, request *http.Request, link links.Link) {
	id := request.PathValue("id")
	if !ytmusic.IsPlaylistID(id) {
		writeNotFound(writer)
		return
	}
	page, err := server.options.Catalogue.Playlist(request.Context(), id, country(request))
	page.Songs = allowed(page.Songs, link)
	answer(writer, page, err)
}

func (server *server) radio(writer http.ResponseWriter, request *http.Request, link links.Link) {
	var seed catalogue.Seed
	if !reply.Read(writer, request, &seed) {
		return
	}
	songs, err := server.options.Catalogue.Radio(request.Context(), seed, country(request))
	answer(writer, map[string]any{"songs": allowed(songs, link)}, err)
}

func (server *server) home(writer http.ResponseWriter, request *http.Request, link links.Link) {
	rows, err := server.options.Catalogue.Home(request.Context(), catalogue.HomeWishes{
		Country:   country(request),
		Languages: link.Choices.Languages,
		IsWanted: func(category music.Category) bool {
			return !slices.Contains(link.Choices.HomeOff, category)
		},
	})
	if link.Choices.HideExplicit {
		for position := range rows {
			rows[position].Songs = music.WithoutExplicit(rows[position].Songs)
			rows[position].Albums = music.AlbumsWithoutExplicit(rows[position].Albums)
		}
	}
	answer(writer, map[string]any{"rows": rows}, err)
}

func (server *server) moods(writer http.ResponseWriter, request *http.Request, _ links.Link) {
	moods, err := server.options.Catalogue.Moods(request.Context(), country(request), language(request))
	answer(writer, moods, err)
}

func (server *server) mood(writer http.ResponseWriter, request *http.Request, _ links.Link) {
	id := request.PathValue("id")
	if !ytmusic.IsMoodID(id) {
		writeNotFound(writer)
		return
	}
	page, err := server.options.Catalogue.Mood(request.Context(), id, country(request), language(request))
	answer(writer, page, err)
}

func (server *server) importPlaylist(writer http.ResponseWriter, request *http.Request, link links.Link) {
	var wanted struct {
		URL string `json:"url"`
	}
	if !reply.Read(writer, request, &wanted) {
		return
	}
	page, err := server.options.Catalogue.Import(request.Context(), wanted.URL)
	if errors.Is(err, catalogue.ErrLink) {
		reply.Error(writer, http.StatusBadRequest, "unsupported_link",
			"Use a link to a playlist or an album on YouTube or YouTube Music.")
		return
	}
	page.Songs = allowed(page.Songs, link)
	answer(writer, page, err)
}

func (server *server) lyrics(writer http.ResponseWriter, request *http.Request, _ links.Link) {
	var query catalogue.LyricsQuery
	if !reply.Read(writer, request, &query) {
		return
	}
	lyrics, err := server.options.Catalogue.Lyrics(request.Context(), query)
	answer(writer, lyrics, err)
}

func (server *server) popularPodcasts(writer http.ResponseWriter, request *http.Request, _ links.Link) {
	podcasts, err := server.options.Catalogue.PopularPodcasts(request.Context(), country(request))
	answer(writer, map[string]any{"podcasts": podcasts}, err)
}

func (server *server) podcast(writer http.ResponseWriter, request *http.Request, _ links.Link) {
	id := request.PathValue("id")
	if !ytmusic.IsPodcastID(id) {
		writeNotFound(writer)
		return
	}
	page, err := server.options.Catalogue.Podcast(request.Context(), id, country(request))
	answer(writer, page, err)
}

// findStations gives a country's popular stations when nothing is searched for.
func (server *server) findStations(writer http.ResponseWriter, request *http.Request, _ links.Link) {
	text := request.FormValue("q")
	if len(text) > maxSearchLength {
		reply.Error(writer, http.StatusBadRequest, "invalid_search", "Search for up to 300 characters.")
		return
	}
	found, err := server.options.Stations.Find(request.Context(), text, country(request))
	answer(writer, map[string]any{"stations": found}, err)
}

// allowed leaves out what a listener doesn't want to see.
func allowed(songs []music.Song, link links.Link) []music.Song {
	if link.Choices.HideExplicit {
		return music.WithoutExplicit(songs)
	}
	return songs
}

func searchText(writer http.ResponseWriter, request *http.Request) (string, bool) {
	text := strings.TrimSpace(request.FormValue("q"))
	if text == "" || len(text) > maxSearchLength {
		reply.Error(writer, http.StatusBadRequest, "invalid_search", "Search for 1 to 300 characters.")
		return "", false
	}
	return text, true
}

// country returns whose music to prefer, or nothing for the whole world's.
func country(request *http.Request) string {
	if code := strings.ToUpper(request.FormValue("country")); countryPattern.MatchString(code) {
		return code
	}
	return ""
}

// language returns the language for names that aren't somebody's own, such as moods.
func language(request *http.Request) string {
	if code := request.FormValue("language"); languagePattern.MatchString(code) {
		return code
	}
	return ""
}

// answer sends the value, unless there is an error to explain instead.
func answer(writer http.ResponseWriter, value any, err error) {
	switch {
	case err == nil:
		reply.JSON(writer, http.StatusOK, value)
	case errors.Is(err, ytmusic.ErrNotFound):
		writeNotFound(writer)
	case errors.Is(err, ytmusic.ErrRefused):
		writeBusy(writer, "YouTube doesn't answer right now. Try again in a few minutes.")
	case errors.Is(err, catalogue.ErrQuestion):
		reply.Error(writer, http.StatusBadRequest, "invalid_song", "Say which song, artist, album or playlist.")
	default:
		slog.Warn("could not answer a question about music", "error", err)
		reply.Error(writer, http.StatusBadGateway, "search_failed", "This isn't working right now.")
	}
}

func writeNotFound(writer http.ResponseWriter) {
	reply.Error(writer, http.StatusNotFound, "not_found", "This doesn't exist, or it is private.")
}
