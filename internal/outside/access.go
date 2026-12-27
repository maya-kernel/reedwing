// Package outside makes Reedwing reachable away from home at the host's own domain, through
// a Cloudflare Tunnel that Reedwing runs itself or through the host's reverse proxy.
package outside

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"sync"

	"github.com/maya-kernel/reedwing/internal/jsonfile"
)

// Mode is the way in from outside.
type Mode string

const (
	ModeOff    Mode = "off"
	ModeTunnel Mode = "tunnel"
	ModeProxy  Mode = "proxy"
)

const secretBytes = 32

var (
	ErrMode      = errors.New("there is no such way in")
	ErrToken     = errors.New("there is no tunnel token in the text")
	ErrOff       = errors.New("no way in is chosen")
	ErrNoAddress = errors.New("no address is checked")
	ErrChecking  = errors.New("a check is already running")
)

// kept is what stays when Reedwing stops.
type kept struct {
	// Secret proves that an address leads to this Reedwing and to no other.
	Secret []byte `json:"secret"`
	Mode   Mode   `json:"mode"`
	// Token lets cloudflared run the host's tunnel. It never leaves the server.
	Token *tunnelToken `json:"token,omitempty"`
	// Addresses holds each way's checked address, so switching pauses a way instead of
	// erasing it.
	Addresses map[Mode]string `json:"addresses,omitempty"`
}

// State is what the admin page shows.
type State struct {
	Mode Mode `json:"mode"`
	// Address is the checked address of the chosen way, or empty.
	Address string `json:"address"`
	// Paused holds the addresses of the ways that aren't chosen.
	Paused map[Mode]string `json:"paused"`
	Tunnel TunnelState     `json:"tunnel"`
	// Port is where the tunnel finds Reedwing.
	Port string `json:"port"`
}

// TunnelState says how the tunnel is doing, without its token.
type TunnelState struct {
	Status
	HasToken bool   `json:"hasToken"`
	ID       string `json:"id"`
}

// Options configures the ways in.
type Options struct {
	// Path is the file that keeps the setup.
	Path string
	// Port is the one Reedwing listens on.
	Port string
	// Program is cloudflared.
	Program string
}

// Access knows how Reedwing is reached from outside. It is safe for concurrent use.
type Access struct {
	path   string
	port   string
	tunnel *tunnel
	client *http.Client

	// changing lets one change of the way in finish before the next one. Stopping the tunnel
	// can take seconds, which must not hold up the page.
	changing sync.Mutex

	mutex      sync.Mutex
	kept       kept
	isChecking bool
}

// Open reads the setup. Run brings the tunnel up.
func Open(options Options) (*Access, error) {
	access := &Access{
		path:   options.Path,
		port:   options.Port,
		tunnel: newTunnel(options.Program),
		client: newCheckClient(),
		kept:   kept{Mode: ModeOff},
	}
	if err := jsonfile.Read(options.Path, &access.kept); err != nil {
		return nil, err
	}
	if len(access.kept.Secret) == secretBytes {
		return access, nil
	}
	return access, access.change(func(next *kept) {
		next.Secret = make([]byte, secretBytes)
		rand.Read(next.Secret)
	})
}

// Run keeps the tunnel up while it is chosen, until the context ends.
func (access *Access) Run(ctx context.Context) {
	access.followMode()
	<-ctx.Done()

	access.changing.Lock()
	defer access.changing.Unlock()
	access.tunnel.stop()
}

// State returns how things are now.
func (access *Access) State() State {
	current := access.current()
	paused := map[Mode]string{}
	maps.Copy(paused, current.Addresses)
	delete(paused, current.Mode)

	tunnel := TunnelState{Status: access.tunnel.currentStatus()}
	if current.Token != nil {
		tunnel.HasToken = true
		tunnel.ID = current.Token.ID
	}
	return State{
		Mode:    current.Mode,
		Address: current.Addresses[current.Mode],
		Paused:  paused,
		Tunnel:  tunnel,
		Port:    access.port,
	}
}

// Address returns the checked address of the chosen way in, or nothing.
func (access *Access) Address() string {
	current := access.current()
	return current.Addresses[current.Mode]
}

// Choose picks a way in. The one left keeps its address, and the tunnel its token.
func (access *Access) Choose(mode Mode) error {
	if mode != ModeOff && mode != ModeTunnel && mode != ModeProxy {
		return ErrMode
	}
	if err := access.change(func(next *kept) { next.Mode = mode }); err != nil {
		return err
	}
	access.followMode()
	return nil
}

// SaveToken takes the token from what was pasted, which may be the whole command around it,
// and starts the tunnel.
func (access *Access) SaveToken(pasted string) error {
	token := findToken(pasted)
	if token == nil {
		return ErrToken
	}
	err := access.change(func(next *kept) {
		// Another tunnel has other addresses.
		if next.Token == nil || next.Token.ID != token.ID {
			delete(next.Addresses, ModeTunnel)
		}
		next.Token = token
		next.Mode = ModeTunnel
	})
	if err != nil {
		return err
	}
	access.followMode()
	return nil
}

// RemoveToken stops the tunnel and forgets its token and address.
func (access *Access) RemoveToken() error {
	err := access.change(func(next *kept) {
		next.Token = nil
		delete(next.Addresses, ModeTunnel)
		if next.Mode == ModeTunnel {
			next.Mode = ModeOff
		}
	})
	if err != nil {
		return err
	}
	access.followMode()
	return nil
}

// ForgetAddress keeps the way in, without its address.
func (access *Access) ForgetAddress() error {
	return access.change(func(next *kept) { delete(next.Addresses, next.Mode) })
}

// Check asks for this Reedwing at an address, through the internet. An address that works is
// kept. The message says what is wrong with one that doesn't.
func (access *Access) Check(ctx context.Context, typed string) (message string, err error) {
	before, err := access.startCheck()
	if err != nil {
		return "", err
	}
	defer access.endCheck()

	origin, isAddress := cleanOrigin(typed)
	if !isAddress {
		return access.explain(problemAddress), nil
	}
	if problem := access.ask(ctx, origin); problem != "" {
		slog.Info("the outside address doesn't work yet", "problem", problem)
		return access.explain(problem), nil
	}
	return "", access.change(func(next *kept) {
		// The tunnel may have been replaced meanwhile. Its address then says nothing.
		if before.Mode == ModeTunnel && !isSameTunnel(before.Token, next.Token) {
			return
		}
		next.Addresses[before.Mode] = origin
	})
}

// CheckPrivacy asks for this Reedwing at its own address once more. The message says why the
// admin page can't be opened there, or is empty.
func (access *Access) CheckPrivacy(ctx context.Context) (address, message string, err error) {
	before, err := access.startCheck()
	if err != nil {
		return "", "", err
	}
	defer access.endCheck()

	address = before.Addresses[before.Mode]
	if address == "" {
		return "", "", ErrNoAddress
	}
	if problem := access.askForPrivacy(ctx, address); problem != "" {
		return address, access.explain(problem), nil
	}
	return address, "", nil
}

func (access *Access) startCheck() (kept, error) {
	access.mutex.Lock()
	defer access.mutex.Unlock()
	if access.kept.Mode == ModeOff {
		return kept{}, ErrOff
	}
	if access.isChecking {
		return kept{}, ErrChecking
	}
	access.isChecking = true
	return access.kept, nil
}

func (access *Access) endCheck() {
	access.mutex.Lock()
	defer access.mutex.Unlock()
	access.isChecking = false
}

func isSameTunnel(one, other *tunnelToken) bool {
	return one != nil && other != nil && one.ID == other.ID
}

// followMode starts or stops the tunnel to fit what is chosen by the time it is its turn.
func (access *Access) followMode() {
	access.changing.Lock()
	defer access.changing.Unlock()

	current := access.current()
	if current.Mode != ModeTunnel || current.Token == nil {
		access.tunnel.stop()
		return
	}
	access.tunnel.start(current.Token.Text)
}

func (access *Access) current() kept {
	access.mutex.Lock()
	defer access.mutex.Unlock()
	return access.kept
}

// change replaces what is kept, once it is safely in the file. What current returned earlier
// stays as it was.
func (access *Access) change(edit func(next *kept)) error {
	access.mutex.Lock()
	defer access.mutex.Unlock()

	next := access.kept
	next.Addresses = maps.Clone(next.Addresses)
	if next.Addresses == nil {
		next.Addresses = map[Mode]string{}
	}
	edit(&next)
	if err := jsonfile.Write(access.path, next); err != nil {
		return err
	}
	access.kept = next
	return nil
}
