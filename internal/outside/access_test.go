package outside

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheTunnelRunsFromAPastedCommand(t *testing.T) {
	access := newAccess(t)
	token := tokenFor(tunnelOne, "a secret")
	if err := access.SaveToken("hello"); !errors.Is(err, ErrToken) {
		t.Fatalf("saving no token gave %v", err)
	}
	must(t, access.SaveToken("sudo cloudflared service install "+token))
	waitFor(t, access, TunnelConnected)

	state := access.State()
	if state.Mode != ModeTunnel || !state.Tunnel.HasToken || state.Tunnel.ID != tunnelOne {
		t.Errorf("the state is %+v", state)
	}
	shown, err := json.Marshal(state)
	must(t, err)
	if strings.Contains(string(shown), token) {
		t.Error("the state shows the token")
	}

	must(t, access.RemoveToken())
	if state := access.State(); state.Mode != ModeOff || state.Tunnel.HasToken || state.Tunnel.Connection != TunnelOff {
		t.Errorf("after removing, the state is %+v", state)
	}
}

func TestARefusedTokenIsExplainedAndReplaced(t *testing.T) {
	access := newAccess(t)
	must(t, access.SaveToken(tokenFor(tunnelOne, badSecret)))
	if status := waitFor(t, access, TunnelRetrying); !strings.Contains(status.Problem, "refused this token") {
		t.Errorf("the problem is %q", status.Problem)
	}
	must(t, access.SaveToken(tokenFor(tunnelOne, "a secret")))
	if status := waitFor(t, access, TunnelConnected); status.Problem != "" {
		t.Errorf("a connected tunnel has the problem %q", status.Problem)
	}
}

func TestAMissingProgramIsNotTriedAgain(t *testing.T) {
	access := newAccess(t)
	access.tunnel.program = filepath.Join(t.TempDir(), "no-cloudflared")
	must(t, access.SaveToken(tokenFor(tunnelOne, "a secret")))
	if status := waitFor(t, access, TunnelFailed); !strings.Contains(status.Problem, "isn't part of this install") {
		t.Errorf("the problem is %q", status.Problem)
	}
}

func TestTheTunnelComesBackAfterARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outside.json")
	before := openAccess(t, path)
	must(t, before.SaveToken(tokenFor(tunnelOne, "a secret")))
	before.tunnel.stop()

	after := openAccess(t, path)
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() { defer close(finished); after.Run(ctx) }()
	waitFor(t, after, TunnelConnected)
	cancel()
	<-finished
	if status := after.State().Tunnel; status.Connection != TunnelOff {
		t.Errorf("after stopping, the tunnel is %s", status.Connection)
	}
	if before.sign("text") != after.sign("text") {
		t.Error("the secret changed with the restart")
	}
}

func TestSwitchingPausesAWayInsteadOfErasingIt(t *testing.T) {
	access := newAccess(t)
	access.leadTo(serveChecks(t, access))
	use := func(address string) {
		t.Helper()
		message, err := access.Check(t.Context(), address)
		must(t, err)
		if message != "" {
			t.Fatalf("%s doesn't work: %s", address, message)
		}
	}

	must(t, access.SaveToken(tokenFor(tunnelOne, "a secret")))
	use("http://tunnel.example.com")
	must(t, access.Choose(ModeProxy))
	state := access.State()
	if state.Address != "" || state.Paused[ModeTunnel] != "http://tunnel.example.com" || state.Tunnel.Connection != TunnelOff || !state.Tunnel.HasToken {
		t.Errorf("with the proxy, the state is %+v", state)
	}

	use("http://proxy.example.com")
	must(t, access.Choose(ModeTunnel))
	waitFor(t, access, TunnelConnected)
	if state := access.State(); state.Address != "http://tunnel.example.com" || state.Paused[ModeProxy] != "http://proxy.example.com" {
		t.Errorf("back at the tunnel, the state is %+v", state)
	}

	must(t, access.Choose(ModeOff))
	if state := access.State(); state.Address != "" || len(state.Paused) != 2 {
		t.Errorf("switched off, the state is %+v", state)
	}
	if err := access.Choose("somewhere"); !errors.Is(err, ErrMode) {
		t.Errorf("an unknown way in gave %v", err)
	}
}

func TestAnotherTunnelNeedsItsAddressChecked(t *testing.T) {
	access := newAccess(t)
	access.leadTo(serveChecks(t, access))
	must(t, access.SaveToken(tokenFor(tunnelOne, "a secret")))
	_, err := access.Check(t.Context(), "http://music.example.com")
	must(t, err)

	must(t, access.SaveToken(tokenFor(tunnelOne, "a new secret")))
	if address := access.State().Address; address != "http://music.example.com" {
		t.Errorf("a new token for the same tunnel leaves the address %q", address)
	}
	must(t, access.SaveToken(tokenFor(tunnelTwo, "a secret")))
	if address := access.State().Address; address != "" {
		t.Errorf("another tunnel has the address %q", address)
	}
}

func TestOneCheckAtATime(t *testing.T) {
	access := newAccess(t)
	if _, err := access.Check(t.Context(), "music.example.com"); !errors.Is(err, ErrOff) {
		t.Errorf("a check without a way in gave %v", err)
	}
	must(t, access.Choose(ModeProxy))

	asked, answer := make(chan struct{}), make(chan struct{})
	access.leadTo(answerWith(t, func(writer http.ResponseWriter, _ *http.Request) {
		close(asked)
		<-answer
		writer.WriteHeader(http.StatusBadGateway)
	}))
	finished := make(chan struct{})
	go func() { defer close(finished); access.Check(context.Background(), "http://music.example.com") }()
	<-asked
	if _, err := access.Check(t.Context(), "music.example.com"); !errors.Is(err, ErrChecking) {
		t.Errorf("a second check gave %v", err)
	}
	close(answer)
	<-finished
	if address := access.State().Address; address != "" {
		t.Errorf("a failed address was kept: %q", address)
	}
}
