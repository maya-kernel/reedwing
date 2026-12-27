// Package admin is the page for the person who runs Reedwing. It answers at home, and at the
// host's own domain when the host switches that on. Others can open it too, so all its calls
// need the account.
package admin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/ability"
	"github.com/maya-kernel/reedwing/internal/audio"
	"github.com/maya-kernel/reedwing/internal/checkup"
	"github.com/maya-kernel/reedwing/internal/links"
	"github.com/maya-kernel/reedwing/internal/listeners"
	"github.com/maya-kernel/reedwing/internal/outside"
	"github.com/maya-kernel/reedwing/internal/pages"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/settings"
	"github.com/maya-kernel/reedwing/internal/song"
	"github.com/maya-kernel/reedwing/internal/throttle"
	"github.com/maya-kernel/reedwing/internal/tidal"
	"github.com/maya-kernel/reedwing/internal/updates"
	"github.com/maya-kernel/reedwing/internal/youtube"
)

const (
	bytesPerMegabyte  = 1 << 20
	maxWrongSignIns   = 10
	wrongSignInPeriod = time.Minute

	// These are for each visitor from outside. An open page asks for its state 12 times a minute.
	maxOutsideRequests   = 180
	outsideRequestPeriod = time.Minute
	maxOutsideSignIns    = 5
	outsideSignInPeriod  = 15 * time.Minute
)

// Checkup looks after the helpers.
type Checkup interface {
	Parts(ctx context.Context) checkup.Parts
	PlayTestSong(ctx context.Context) checkup.TestResult
}

// Updates keeps the programs that Reedwing depends on new.
type Updates interface {
	State(ctx context.Context) updates.State
	Start()
}

// Options configures the admin page.
type Options struct {
	Account   *Account
	Links     *links.Store
	Listeners *listeners.Listeners
	Library   *audio.Library
	Settings  *settings.Store
	Checkup   Checkup
	Updates   Updates
	Login     *youtube.Login
	Cookies   *youtube.Cookies
	Checker   AccountChecker
	Tidal     *tidal.Account
	Outside   *outside.Access
}

type admin struct {
	options  Options
	sessions *sessions

	// One sign-in is checked at a time, so many at once can't get past the limit.
	signingIn    sync.Mutex
	wrongSignIns *throttle.Throttle

	outsideRequests *throttle.Visitors
	outsideSignIns  *throttle.Visitors
	outsideSetup    outsideSetup
}

// AddRoutes serves the page at / and its calls under /admin/.
func AddRoutes(mux *http.ServeMux, options Options) {
	admin := &admin{
		options:         options,
		sessions:        newSessions(),
		wrongSignIns:    throttle.New(maxWrongSignIns, wrongSignInPeriod),
		outsideRequests: throttle.NewVisitors(maxOutsideRequests, outsideRequestPeriod),
		outsideSignIns:  throttle.NewVisitors(maxOutsideSignIns, outsideSignInPeriod),
	}

	// Refuses changes that another website asks the browser to make.
	protection := http.NewCrossOriginProtection()
	handle := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, admin.guard(protection.Handler(handler)))
	}

	mux.HandleFunc("GET /{$}", showStartPage)
	handle("GET /admin", pages.Admin)
	handle("POST /admin/account", onlyAtHome(admin.createAccount))
	handle("POST /admin/session", admin.signIn)
	handle("DELETE /admin/session", admin.signOut)
	handle("GET /admin/state", admin.requireSession(admin.state))
	handle("POST /admin/links", admin.requireSession(admin.createLink))
	handle("PATCH /admin/links/{id}", admin.requireSession(admin.changeLink))
	handle("DELETE /admin/links/{id}", admin.requireSession(admin.removeLink))
	handle("PUT /admin/settings", admin.requireSession(admin.saveSettings))
	handle("POST /admin/test-song", admin.requireSession(admin.playTestSong))
	handle("POST /admin/update", admin.requireSession(admin.update))
	handle("POST /admin/youtube/lavalink", admin.requireSession(admin.startLogin))
	handle("DELETE /admin/youtube/lavalink", admin.requireSession(admin.endLogin))
	handle("PUT /admin/youtube/cookies", onlyAtHome(admin.requireSession(admin.saveCookies)))
	handle("DELETE /admin/youtube/cookies", admin.requireSession(admin.removeCookies))
	handle("POST /admin/tidal", admin.requireSession(admin.signInToTidal))
	handle("DELETE /admin/tidal", admin.requireSession(admin.signOutOfTidal))
	handle("PUT /admin/outside/mode", onlyAtHome(admin.requireSession(admin.chooseWayIn)))
	handle("PUT /admin/outside/tunnel", onlyAtHome(admin.requireSession(admin.saveTunnel)))
	handle("DELETE /admin/outside/tunnel", onlyAtHome(admin.requireSession(admin.removeTunnel)))
	handle("POST /admin/outside/check", onlyAtHome(admin.requireSession(admin.checkAddress)))
	handle("DELETE /admin/outside/address", onlyAtHome(admin.requireSession(admin.forgetAddress)))
	handle("POST /admin/outside/page", onlyAtHome(admin.requireSession(admin.prepareOutsidePage)))
	handle("PUT /admin/outside/page", onlyAtHome(admin.requireSession(admin.openOutsidePage)))
	handle("DELETE /admin/outside/page", onlyAtHome(admin.requireSession(admin.closeOutsidePage)))
}

// linkRow leaves out the hash of the key, which the page has no use for.
type linkRow struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	KeyStart string       `json:"keyStart"`
	Choices  song.Choices `json:"choices"`
	LastUsed string       `json:"lastUsed"`
	IsOn     bool         `json:"isOn"`
	// Exceptions are this key's own switches.
	Exceptions  ability.Exceptions `json:"exceptions"`
	HasLossless bool               `json:"hasLossless"`
}

func (admin *admin) state(writer http.ResponseWriter, request *http.Request) {
	rows := []linkRow{}
	for _, link := range admin.options.Links.All() {
		rows = append(rows, linkRow{
			ID:          link.ID,
			Name:        link.Name,
			KeyStart:    link.KeyStart,
			Choices:     link.Choices,
			LastUsed:    link.LastUsed,
			IsOn:        !link.IsOff,
			Exceptions:  link.Exceptions,
			HasLossless: link.HasLossless,
		})
	}

	reply.JSON(writer, http.StatusOK, map[string]any{
		"parts":     admin.options.Checkup.Parts(request.Context()),
		"listening": admin.options.Listeners.Count(),
		"usedBytes": admin.options.Library.UsedBytes(),
		"updates":   admin.options.Updates.State(request.Context()),
		"settings":  admin.options.Settings.Current(),
		"links":     rows,
		"abilities": ability.All(),
		"login":     admin.options.Login.State(),
		"cookies":   admin.options.Cookies.State(),
		"tidal":     admin.options.Tidal.State(),
		"outside":   admin.options.Outside.State(),
		// The page leaves out what doesn't work from outside.
		"isAtHome":      outside.IsFromHome(request),
		"isOpenOutside": admin.isOpenOutside(),
	})
}

// createLink sends the whole key, for the only time.
func (admin *admin) createLink(writer http.ResponseWriter, _ *http.Request) {
	link, key, err := admin.options.Links.Create()
	if err != nil {
		writeOutcome(writer, err)
		return
	}
	reply.JSON(writer, http.StatusCreated, map[string]string{"id": link.ID, "key": key})
}

// changeLink takes one change at a time.
func (admin *admin) changeLink(writer http.ResponseWriter, request *http.Request) {
	var wanted struct {
		IsOn        *bool               `json:"isOn"`
		Exceptions  *ability.Exceptions `json:"exceptions"`
		HasLossless *bool               `json:"hasLossless"`
	}
	if !reply.Read(writer, request, &wanted) {
		return
	}

	linkID := request.PathValue("id")
	switch {
	case wanted.IsOn != nil:
		writeOutcome(writer, admin.switchLink(linkID, *wanted.IsOn))
	case wanted.Exceptions != nil:
		writeOutcome(writer, admin.options.Links.SetExceptions(linkID, *wanted.Exceptions))
	case wanted.HasLossless != nil:
		writeOutcome(writer, admin.options.Links.AllowLossless(linkID, *wanted.HasLossless))
	default:
		reply.Error(writer, http.StatusBadRequest, "invalid_body", "Say what to change.")
	}
}

func (admin *admin) switchLink(linkID string, isOn bool) error {
	if err := admin.options.Links.SwitchOn(linkID, isOn); err != nil {
		return err
	}
	if !isOn {
		admin.options.Listeners.Stop(linkID)
	}
	return nil
}

func (admin *admin) removeLink(writer http.ResponseWriter, request *http.Request) {
	linkID := request.PathValue("id")
	err := admin.options.Links.Remove(linkID)
	if err == nil {
		admin.options.Listeners.Stop(linkID)
	}
	writeOutcome(writer, err)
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
	admin.options.Updates.Start()
	writer.WriteHeader(http.StatusAccepted)
}

func writeOutcome(writer http.ResponseWriter, err error) {
	switch {
	case err == nil:
		writer.WriteHeader(http.StatusNoContent)
	case errors.Is(err, links.ErrNotFound):
		reply.Error(writer, http.StatusNotFound, "not_found", "This is already gone.")
	case errors.Is(err, links.ErrFull):
		reply.Error(writer, http.StatusConflict, "full", "There are too many API keys. Remove one first.")
	case errors.Is(err, errAccountExists):
		reply.Error(writer, http.StatusConflict, "account_exists", "There is an account already. Reload the page to sign in.")
	case errors.Is(err, errUserName):
		reply.Error(writer, http.StatusBadRequest, "invalid_user_name", "Use a user name of 1 to 40 characters.")
	case errors.Is(err, errPassword):
		reply.Error(writer, http.StatusBadRequest, "invalid_password", "Use a password of at least 8 characters.")
	case errors.Is(err, settings.ErrAddress):
		reply.Error(writer, http.StatusBadRequest, "invalid_address", "Use an address like https://music.example.com.")
	case errors.Is(err, settings.ErrListeners):
		reply.Error(writer, http.StatusBadRequest, "invalid_listeners", "Use a number from 1 to 100.")
	case errors.Is(err, ability.ErrUnknown):
		reply.Error(writer, http.StatusBadRequest, "invalid_ability", "Reedwing can't do this.")
	case errors.Is(err, youtube.ErrNoAccount):
		reply.Error(writer, http.StatusBadRequest, "no_youtube_account",
			"There is no YouTube sign-in in this file. Sign in at youtube.com, then export the cookies again.")
	case errors.Is(err, settings.ErrCache):
		reply.Error(writer, http.StatusBadRequest, "invalid_cache", "Use a size from 0.1 to 1000 GB.")
	default:
		slog.Error("could not save a change", "error", err)
		reply.Error(writer, http.StatusInternalServerError, "not_saved", "That didn't work. Try again.")
	}
}
