package admin

import (
	"errors"
	"net/http"

	"github.com/maya-kernel/reedwing/internal/outside"
	"github.com/maya-kernel/reedwing/internal/reply"
)

func (admin *admin) chooseWayIn(writer http.ResponseWriter, request *http.Request) {
	var wanted struct {
		Mode outside.Mode `json:"mode"`
	}
	if reply.Read(writer, request, &wanted) {
		writeOutsideOutcome(writer, admin.options.Outside.Choose(wanted.Mode))
	}
}

func (admin *admin) saveTunnel(writer http.ResponseWriter, request *http.Request) {
	var pasted struct {
		Command string `json:"command"`
	}
	if reply.Read(writer, request, &pasted) {
		writeOutsideOutcome(writer, admin.options.Outside.SaveToken(pasted.Command))
	}
}

func (admin *admin) removeTunnel(writer http.ResponseWriter, _ *http.Request) {
	writeOutsideOutcome(writer, admin.options.Outside.RemoveToken())
}

func (admin *admin) forgetAddress(writer http.ResponseWriter, _ *http.Request) {
	writeOutsideOutcome(writer, admin.options.Outside.ForgetAddress())
}

func (admin *admin) checkAddress(writer http.ResponseWriter, request *http.Request) {
	var typed struct {
		Address string `json:"address"`
	}
	if !reply.Read(writer, request, &typed) {
		return
	}
	problem, err := admin.options.Outside.Check(request.Context(), typed.Address)
	if err != nil {
		writeOutsideOutcome(writer, err)
		return
	}
	reply.JSON(writer, http.StatusOK, map[string]any{"isWorking": problem == "", "problem": problem})
}

func writeOutsideOutcome(writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, outside.ErrMode):
		reply.Error(writer, http.StatusBadRequest, "invalid_mode", "There is no such way in.")
	case errors.Is(err, outside.ErrToken):
		reply.Error(writer, http.StatusBadRequest, "invalid_token",
			"That isn't a tunnel token. Copy the command or token from the tunnel's page in Cloudflare and paste it here.")
	case errors.Is(err, outside.ErrOff):
		reply.Error(writer, http.StatusConflict, "outside_off", "Choose how Reedwing is reached first.")
	case errors.Is(err, outside.ErrNoAddress):
		reply.Error(writer, http.StatusConflict, "no_address", "Check your address first.")
	case errors.Is(err, outside.ErrChecking):
		reply.Error(writer, http.StatusConflict, "checking", "A check is already running.")
	default:
		writeOutcome(writer, err)
	}
}
