package admin

import (
	"net/http"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/qr"
	"github.com/maya-kernel/reedwing/internal/reply"
	"github.com/maya-kernel/reedwing/internal/totp"
)

const appName = "Reedwing"

// outsideSetup waits for the first code, which proves that the host's app has the secret.
type outsideSetup struct {
	mutex   sync.Mutex
	pending *outsideSignIn
}

func (setup *outsideSetup) set(pending *outsideSignIn) {
	setup.mutex.Lock()
	defer setup.mutex.Unlock()
	setup.pending = pending
}

func (setup *outsideSetup) get() *outsideSignIn {
	setup.mutex.Lock()
	defer setup.mutex.Unlock()
	return setup.pending
}

// prepareOutsidePage checks the address and gives the host what their authenticator app needs.
func (admin *admin) prepareOutsidePage(writer http.ResponseWriter, request *http.Request) {
	address, problem, err := admin.options.Outside.CheckPrivacy(request.Context())
	if err != nil {
		writeOutsideOutcome(writer, err)
		return
	}
	if problem != "" {
		reply.Error(writer, http.StatusConflict, "not_private", problem)
		return
	}

	secret := totp.NewSecret()
	setupAddress := totp.SetupAddress(appName, secret)
	picture, err := qr.Path(setupAddress)
	if err != nil {
		writeOutcome(writer, err)
		return
	}
	admin.outsideSetup.set(&outsideSignIn{Address: address, CodeSecret: secret})
	reply.JSON(writer, http.StatusOK, map[string]string{
		"secret": secret, "setupAddress": setupAddress, "picture": picture,
	})
}

func (admin *admin) openOutsidePage(writer http.ResponseWriter, request *http.Request) {
	var given struct {
		Code string `json:"code"`
	}
	if !reply.Read(writer, request, &given) {
		return
	}
	pending := admin.outsideSetup.get()
	if pending == nil {
		reply.Error(writer, http.StatusConflict, "not_prepared", "Start again to get a new QR code.")
		return
	}
	if _, isRight := totp.Step(pending.CodeSecret, given.Code, time.Now()); !isRight {
		reply.Error(writer, http.StatusBadRequest, "wrong_code", "That code isn't right. Enter the one your app shows now.")
		return
	}

	if err := admin.options.Account.setOutside(pending); err != nil {
		writeOutcome(writer, err)
		return
	}
	admin.outsideSetup.set(nil)
	admin.sessions.endOutside()
	writer.WriteHeader(http.StatusNoContent)
}

// closeOutsidePage also signs out everyone who came from outside.
func (admin *admin) closeOutsidePage(writer http.ResponseWriter, _ *http.Request) {
	err := admin.options.Account.setOutside(nil)
	if err == nil {
		admin.sessions.endOutside()
	}
	writeOutcome(writer, err)
}
