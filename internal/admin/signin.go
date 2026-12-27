package admin

import (
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/maya-kernel/reedwing/internal/outside"
	"github.com/maya-kernel/reedwing/internal/reply"
)

type credentials struct {
	UserName string `json:"userName"`
	Password string `json:"password"`
	// Code comes from the host's authenticator app. Only visitors from outside need one.
	Code string `json:"code"`
}

func (admin *admin) createAccount(writer http.ResponseWriter, request *http.Request) {
	if !isDirectAddress(request.Host) {
		reply.Error(writer, http.StatusForbidden, "wrong_address",
			"Open this page at localhost or an IP address to create the account.")
		return
	}
	var wanted credentials
	if !reply.Read(writer, request, &wanted) {
		return
	}
	if err := admin.options.Account.create(wanted.UserName, wanted.Password); err != nil {
		writeOutcome(writer, err)
		return
	}
	admin.sessions.start(writer, request)
	writer.WriteHeader(http.StatusNoContent)
}

// isDirectAddress refuses names. Another website could point its own name at this
// computer and so create the account before the host does.
func isDirectAddress(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	_, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil || host == "localhost"
}

func (admin *admin) signIn(writer http.ResponseWriter, request *http.Request) {
	var given credentials
	if !reply.Read(writer, request, &given) {
		return
	}
	if !outside.IsFromHome(request) {
		admin.signInFromOutside(writer, request, given)
		return
	}

	admin.signingIn.Lock()
	defer admin.signingIn.Unlock()
	if admin.wrongSignIns.IsBlocked() {
		reply.Error(writer, http.StatusTooManyRequests, "slow_down", "Too many wrong tries. Try again in a minute.")
		return
	}
	if !admin.options.Account.isRight(given.UserName, given.Password) {
		admin.wrongSignIns.Mistake()
		reply.Error(writer, http.StatusForbidden, "wrong_sign_in", "The user name or password is wrong.")
		return
	}
	admin.sessions.start(writer, request)
	writer.WriteHeader(http.StatusNoContent)
}

// signInFromOutside has limits of its own, so strangers can't keep the host out at home. Neither
// can they elsewhere: each visitor only uses up their own tries.
func (admin *admin) signInFromOutside(writer http.ResponseWriter, request *http.Request, given credentials) {
	visitor := outside.Visitor(request)
	if wait := admin.outsideSignIns.Try(visitor); wait > 0 {
		writeSlowDown(writer, wait)
		return
	}
	if !admin.options.Account.isRightFromOutside(given) {
		reply.Error(writer, http.StatusForbidden, "wrong_sign_in", "The user name, password or code is wrong.")
		return
	}

	admin.outsideSignIns.Forget(visitor)
	admin.sessions.start(writer, request)
	slog.Info("the host signed in to the admin page from outside")
	writer.WriteHeader(http.StatusNoContent)
}

func (admin *admin) signOut(writer http.ResponseWriter, request *http.Request) {
	admin.sessions.end(writer, request)
	writer.WriteHeader(http.StatusNoContent)
}
