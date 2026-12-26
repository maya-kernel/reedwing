// Package admin is the page for the person who runs Reedwing. It has its own port, so
// that sharing the public one never shares this.
package admin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/checkup"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/pages"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/settings"
	"github.com/maya-kernel/reedwing/internal/song"
	"github.com/maya-kernel/reedwing/internal/throttle"
	"github.com/maya-kernel/reedwing/internal/ytdlp"
)

const (
	bytesPerMegabyte = 1 << 20
	maxWrongKeys     = 10
	wrongKeyPeriod   = time.Minute
)

// Checkup looks after the helpers.
type Checkup interface {
	Parts(ctx context.Context) checkup.Parts
	PlayTestSong(ctx context.Context) checkup.TestResult
}

// Updater keeps yt-dlp new.
type Updater interface {
	State() ytdlp.UpdateState
	Start()
}

// Options configures the admin page.
type Options struct {
	Key       string
	Links     *links.Store
	Listeners *listeners.Listeners
	Library   *audio.Library
	Settings  *settings.Store
	Checkup   Checkup
	Updater   Updater
}

type admin struct {
	options   Options
	sessions  *sessions
	wrongKeys *throttle.Throttle
}

// New returns the handler for the admin port.
func New(options Options) http.Handler {
	admin := &admin{
		options:   options,
		sessions:  newSessions(options.Key),
		wrongKeys: throttle.New(maxWrongKeys, wrongKeyPeriod),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", pages.Admin)
	pages.AddAssets(mux)
	mux.HandleFunc("POST /session", admin.signIn)
	mux.HandleFunc("DELETE /session", admin.signOut)
	mux.Handle("GET /state", admin.requireSession(admin.state))
	mux.Handle("PATCH /links/{id}", admin.requireSession(admin.switchLink))
	mux.Handle("DELETE /links/{id}", admin.requireSession(admin.removeLink))
	mux.Handle("POST /invites", admin.requireSession(admin.newInvite))
	mux.Handle("DELETE /invites/{code}", admin.requireSession(admin.removeInvite))
	mux.Handle("PUT /settings", admin.requireSession(admin.saveSettings))
	mux.Handle("POST /test-song", admin.requireSession(admin.playTestSong))
	mux.Handle("POST /update", admin.requireSession(admin.update))
	// Refuses changes that another website asks the browser to make.
	return http.NewCrossOriginProtection().Handler(mux)
}

func (admin *admin) requireSession(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !admin.sessions.isSignedIn(request) {
			reply.Error(writer, http.StatusUnauthorized, "signed_out", "Sign in first.")
			return
		}
		next(writer, request)
	})
}

func (admin *admin) signIn(writer http.ResponseWriter, request *http.Request) {
	var given struct {
		Key string `json:"key"`
	}
	if !reply.Read(writer, request, &given) {
		return
	}
	if admin.wrongKeys.IsBlocked() {
		reply.Error(writer, http.StatusTooManyRequests, "slow_down", "Too many wrong keys. Try again in a minute.")
		return
	}
	if !admin.sessions.isRightKey(given.Key) {
		admin.wrongKeys.Mistake()
		reply.Error(writer, http.StatusForbidden, "wrong_key", "This key is wrong.")
		return
	}
	admin.sessions.start(writer)
	writer.WriteHeader(http.StatusNoContent)
}

func (admin *admin) signOut(writer http.ResponseWriter, request *http.Request) {
	admin.sessions.end(writer, request)
	writer.WriteHeader(http.StatusNoContent)
}

// linkRow leaves out the hash of the key, which the page has no use for.
type linkRow struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Choices  song.Choices `json:"choices"`
	LastUsed string       `json:"lastUsed"`
	IsOn     bool         `json:"isOn"`
}

func (admin *admin) state(writer http.ResponseWriter, request *http.Request) {
	rows := []linkRow{}
	for _, link := range admin.options.Links.All() {
		rows = append(rows, linkRow{
			ID:       link.ID,
			Name:     link.Name,
			Choices:  link.Choices,
			LastUsed: link.LastUsed,
			IsOn:     !link.IsOff,
		})
	}

	reply.JSON(writer, http.StatusOK, map[string]any{
		"parts":     admin.options.Checkup.Parts(request.Context()),
		"listening": admin.options.Listeners.Count(),
		"usedBytes": admin.options.Library.UsedBytes(),
		"update":    admin.options.Updater.State(),
		"settings":  admin.options.Settings.Current(),
		"links":     rows,
		"invites":   admin.options.Links.Invites(),
	})
}

func (admin *admin) switchLink(writer http.ResponseWriter, request *http.Request) {
	var wanted struct {
		IsOn *bool `json:"isOn"`
	}
	if !reply.Read(writer, request, &wanted) {
		return
	}
	if wanted.IsOn == nil {
		reply.Error(writer, http.StatusBadRequest, "invalid_body", "Say whether the link is on.")
		return
	}

	linkID := request.PathValue("id")
	err := admin.options.Links.SwitchOn(linkID, *wanted.IsOn)
	if err == nil && !*wanted.IsOn {
		admin.options.Listeners.Stop(linkID)
	}
	writeOutcome(writer, err)
}

func (admin *admin) removeLink(writer http.ResponseWriter, request *http.Request) {
	linkID := request.PathValue("id")
	err := admin.options.Links.Remove(linkID)
	if err == nil {
		admin.options.Listeners.Stop(linkID)
	}
	writeOutcome(writer, err)
}

func (admin *admin) newInvite(writer http.ResponseWriter, _ *http.Request) {
	invite, err := admin.options.Links.NewInvite()
	if err != nil {
		writeOutcome(writer, err)
		return
	}
	reply.JSON(writer, http.StatusCreated, invite)
}

func (admin *admin) removeInvite(writer http.ResponseWriter, request *http.Request) {
	writeOutcome(writer, admin.options.Links.RemoveInvite(request.PathValue("code")))
}

func (admin *admin) saveSettings(writer http.ResponseWriter, request *http.Request) {
	wanted := admin.options.Settings.Current()
	if !reply.Read(writer, request, &wanted) {
		return
	}
	saved, err := admin.options.Settings.Save(wanted)
	if err != nil {
		writeOutcome(writer, err)
		return
	}

	admin.options.Listeners.SetLimit(saved.MaxListeners)
	admin.options.Library.SetMaxBytes(saved.CacheMegabytes * bytesPerMegabyte)
	reply.JSON(writer, http.StatusOK, saved)
}

func (admin *admin) playTestSong(writer http.ResponseWriter, request *http.Request) {
	reply.JSON(writer, http.StatusOK, admin.options.Checkup.PlayTestSong(request.Context()))
}

func (admin *admin) update(writer http.ResponseWriter, _ *http.Request) {
	admin.options.Updater.Start()
	writer.WriteHeader(http.StatusAccepted)
}

func writeOutcome(writer http.ResponseWriter, err error) {
	switch {
	case err == nil:
		writer.WriteHeader(http.StatusNoContent)
	case errors.Is(err, links.ErrNotFound):
		reply.Error(writer, http.StatusNotFound, "not_found", "This is already gone.")
	case errors.Is(err, links.ErrFull):
		reply.Error(writer, http.StatusConflict, "full", "There are too many invites. Remove one first.")
	case errors.Is(err, settings.ErrAddress):
		reply.Error(writer, http.StatusBadRequest, "invalid_address", "Use an address like https://music.example.com.")
	case errors.Is(err, settings.ErrListeners):
		reply.Error(writer, http.StatusBadRequest, "invalid_listeners", "Use a number from 1 to 100.")
	case errors.Is(err, settings.ErrCache):
		reply.Error(writer, http.StatusBadRequest, "invalid_cache", "Use a size from 0.1 to 1000 GB.")
	default:
		slog.Error("could not save a change", "error", err)
		reply.Error(writer, http.StatusInternalServerError, "not_saved", "That didn't work. Try again.")
	}
}
