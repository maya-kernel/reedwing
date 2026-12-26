package admin

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/maya-kernel/reedwing/internal/reply"
)

// AccountChecker finds out whether YouTube accepts the cookies that were just saved.
type AccountChecker interface {
	CheckAccount(ctx context.Context) error
}

func (admin *admin) startLogin(writer http.ResponseWriter, request *http.Request) {
	if err := admin.options.Login.Start(request.Context()); err != nil {
		slog.Warn("could not start signing in to YouTube", "error", err)
		reply.Error(writer, http.StatusBadGateway, "no_code", "YouTube gave no code. Try again in a few minutes.")
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (admin *admin) endLogin(writer http.ResponseWriter, request *http.Request) {
	if err := admin.options.Login.End(request.Context()); err != nil {
		slog.Warn("could not sign out of YouTube", "error", err)
		reply.Error(writer, http.StatusBadGateway, "not_signed_out", "Lavalink isn't answering. Try again.")
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (admin *admin) saveCookies(writer http.ResponseWriter, request *http.Request) {
	if !isPrivateConnection(request) {
		reply.Error(writer, http.StatusForbidden, "not_private",
			"Cookies are as secret as a password. Open this page at localhost or over HTTPS to add them.")
		return
	}
	var given struct {
		File string `json:"file"`
	}
	if !reply.Read(writer, request, &given) {
		return
	}
	if err := admin.options.Cookies.Save(given.File); err != nil {
		writeOutcome(writer, err)
		return
	}

	// The cookies are saved either way. Whether they work shows on the page.
	if err := admin.options.Checker.CheckAccount(request.Context()); err != nil {
		slog.Warn("could not check the YouTube cookies", "error", err)
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (admin *admin) removeCookies(writer http.ResponseWriter, _ *http.Request) {
	writeOutcome(writer, admin.options.Cookies.Remove())
}

// isPrivateConnection says whether nobody on the way can read a request.
func isPrivateConnection(request *http.Request) bool {
	if request.Header.Get("X-Forwarded-Proto") == "https" {
		return true
	}
	host := request.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	address, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return host == "localhost" || err == nil && address.IsLoopback()
}
