package admin

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/maya-kernel/reedwing/internal/outside"
	"github.com/maya-kernel/reedwing/internal/pages"
	"github.com/maya-kernel/reedwing/internal/reply"
)

// onlyHTTPS makes browsers refuse the address without HTTPS from the first visit on.
const onlyHTTPS = "max-age=31536000"

// showStartPage gives visitors from outside the page for making links. The admin page has an
// address of its own there.
func showStartPage(writer http.ResponseWriter, request *http.Request) {
	if !outside.IsFromHome(request) {
		pages.Public(writer, request)
		return
	}
	pages.Admin(writer, request)
}

// guard lets everyone at home through, and visitors from outside only when the host switched
// that on. Otherwise it answers as if there was nothing.
func (admin *admin) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if outside.IsFromHome(request) {
			next.ServeHTTP(writer, request)
			return
		}
		if !admin.isOpenOutside() || !admin.options.Outside.IsPrivateVisit(request) {
			reply.Error(writer, http.StatusNotFound, "not_found", "There is nothing here.")
			return
		}

		writer.Header().Set("Strict-Transport-Security", onlyHTTPS)
		if wait := admin.outsideRequests.Try(outside.Visitor(request)); wait > 0 {
			writeSlowDown(writer, wait)
			return
		}
		next.ServeHTTP(writer, request)
	})
}

// isOpenOutside says whether the page opens at the address in use. After a change of address the
// host has to switch it on again.
func (admin *admin) isOpenOutside() bool {
	address := admin.options.Outside.Address()
	return address != "" && address == admin.options.Account.outsideAddress()
}

// onlyAtHome is for what decides who gets in. Someone who takes over a session from outside
// can't use it to stay.
func onlyAtHome(next http.HandlerFunc) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		if !outside.IsFromHome(request) {
			reply.Error(writer, http.StatusForbidden, "only_at_home", "You can only do this at home.")
			return
		}
		next(writer, request)
	}
}

func (admin *admin) requireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		if !admin.options.Account.exists() {
			reply.Error(writer, http.StatusUnauthorized, "no_account", "Create the account first.")
			return
		}
		if !admin.sessions.isSignedIn(request) {
			writeSignedOut(writer, request)
			return
		}
		next(writer, request)
	}
}

// writeSignedOut tells the page whether to ask for a code.
func writeSignedOut(writer http.ResponseWriter, request *http.Request) {
	code := "signed_out"
	if !outside.IsFromHome(request) {
		code = "signed_out_outside"
	}
	reply.Error(writer, http.StatusUnauthorized, code, "Sign in first.")
}

func writeSlowDown(writer http.ResponseWriter, wait time.Duration) {
	minutes := int(math.Ceil(wait.Minutes()))
	inWords := fmt.Sprintf("%d minutes", minutes)
	if minutes == 1 {
		inWords = "a minute"
	}
	writer.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
	reply.Error(writer, http.StatusTooManyRequests, "slow_down", "Too many tries. Try again in "+inWords+".")
}
