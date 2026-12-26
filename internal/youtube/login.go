// Package youtube keeps the host's own YouTube account, for songs that only play when
// someone is signed in.
package youtube

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/jsonfile"
)

const (
	// YouTube takes a code back after half an hour.
	codeLasts = 30 * time.Minute
	codeWait  = 5 * time.Second
	codeLook  = 100 * time.Millisecond

	// Lavalink forgets the account when it restarts, so it is looked at now and then.
	lookEvery = time.Minute
	// How often to look while someone is entering the code.
	lookWhileWaiting = 3 * time.Second
	// How often to find out whether YouTube still accepts the account.
	checkEvery  = 30 * time.Minute
	callTimeout = 15 * time.Second
)

var (
	// ErrNoCode means Lavalink didn't get a code from YouTube.
	ErrNoCode = errors.New("Lavalink gave no code to sign in with")

	// Lavalink's log also has what people search for. Someone who gets a false code on
	// the admin page could be let into the account, so only lines that the sign-in wrote
	// count.
	codePattern = regexp.MustCompile(`(?m)^\S+ \S+ +INFO \S*\.YoutubeOauth2Handler +: OAUTH INTEGRATION: .* ` +
		`go to (https://www\.(?:google|youtube)\.com/\S+) and enter code ([A-Z0-9-]+)\s*$`)
)

// Lavalink can use a YouTube account. It gets one by asking YouTube for a code, which a
// person then enters on Google's own page.
type Lavalink interface {
	// StartLogin makes Lavalink write a new code to its log.
	StartLogin(ctx context.Context) error
	// LoginToken returns the token of the account in use, or nothing.
	LoginToken(ctx context.Context) (string, error)
	// UseLoginToken switches to an account, or to none. It fails when YouTube refuses.
	UseLoginToken(ctx context.Context, token string) error
}

// Code is what a person enters on Google's page.
type Code struct {
	Text    string `json:"text"`
	Address string `json:"address"`
}

// LoginState is what the admin page may know about the account.
type LoginState struct {
	// IsPossible is false for a Lavalink whose log can't be read.
	IsPossible bool `json:"isPossible"`
	IsSignedIn bool `json:"isSignedIn"`
	// IsRefused means YouTube doesn't accept the account any more.
	IsRefused bool `json:"isRefused"`
	// Code is only there while Lavalink waits for someone to enter it.
	Code *Code `json:"code,omitempty"`
}

// savedLogin is what a restart must not lose.
type savedLogin struct {
	Token string `json:"token"`
	// Code is there while someone may still enter it, until CodeEnds.
	Code     *Code     `json:"code,omitempty"`
	CodeEnds time.Time `json:"codeEnds,omitzero"`
}

// Login signs Lavalink in to YouTube and keeps it signed in. The token never leaves
// this computer. It is safe for concurrent use.
type Login struct {
	lavalink Lavalink
	path     string
	logPath  string
	// hasStarted ends the pause between two looks.
	hasStarted chan struct{}

	// turn lets one thing at a time talk to Lavalink about the account.
	turn sync.Mutex

	// mutex guards what is below, and is never held during a call.
	mutex     sync.Mutex
	saved     savedLogin
	isRefused bool
	checkedAt time.Time
}

// OpenLogin reads the file, which is missing until someone has signed in.
func OpenLogin(lavalink Lavalink, path, logPath string) (*Login, error) {
	login := &Login{lavalink: lavalink, path: path, logPath: logPath, hasStarted: make(chan struct{}, 1)}
	return login, jsonfile.Read(path, &login.saved)
}

// State says how things are.
func (login *Login) State() LoginState {
	login.mutex.Lock()
	defer login.mutex.Unlock()
	return LoginState{
		IsPossible: login.logPath != "",
		IsSignedIn: login.saved.Token != "",
		IsRefused:  login.isRefused,
		Code:       login.saved.Code,
	}
}

// Start gets a new code.
func (login *Login) Start(ctx context.Context) error {
	login.turn.Lock()
	defer login.turn.Unlock()
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	old, _ := login.lastCode()
	if err := login.lavalink.StartLogin(ctx); err != nil {
		return err
	}
	code, err := login.waitForCode(ctx, old)
	if err != nil {
		return err
	}

	if err := login.wait(code); err != nil {
		return err
	}
	select {
	case login.hasStarted <- struct{}{}:
	default:
	}
	return nil
}

// End signs out, or stops waiting for someone to enter the code.
func (login *Login) End(ctx context.Context) error {
	login.turn.Lock()
	defer login.turn.Unlock()
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	if err := login.lavalink.UseLoginToken(ctx, ""); err != nil {
		return err
	}
	return login.keep("")
}

// Run keeps Lavalink signed in until the context ends.
func (login *Login) Run(ctx context.Context) {
	for {
		login.look(ctx)
		pause := lookEvery
		if login.State().Code != nil {
			pause = lookWhileWaiting
		}
		select {
		case <-time.After(pause):
		case <-login.hasStarted:
		case <-ctx.Done():
			return
		}
	}
}

func (login *Login) look(ctx context.Context) {
	login.turn.Lock()
	defer login.turn.Unlock()
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	inUse, err := login.lavalink.LoginToken(ctx)
	if err != nil {
		// Lavalink isn't running. The admin page says so already.
		return
	}
	if login.isWaiting() {
		if inUse != "" {
			login.finish(inUse)
		}
		return
	}
	if login.isDue(inUse) {
		login.apply(ctx)
	}
}

// isWaiting also gives up on a code that is too old.
func (login *Login) isWaiting() bool {
	login.mutex.Lock()
	defer login.mutex.Unlock()
	if login.saved.Code != nil && time.Now().After(login.saved.CodeEnds) {
		login.saved.Code = nil
	}
	return login.saved.Code != nil
}

func (login *Login) finish(token string) {
	if err := login.keep(token); err != nil {
		slog.Error("could not save the YouTube account", "error", err)
	}
}

// isDue says whether Lavalink uses another account than the saved one, which also happens
// when a code is entered after all, or whether it is time to check the account.
func (login *Login) isDue(inUse string) bool {
	login.mutex.Lock()
	defer login.mutex.Unlock()
	if inUse != login.saved.Token && !login.isRefused {
		return true
	}
	return login.saved.Token != "" && time.Since(login.checkedAt) >= checkEvery
}

func (login *Login) apply(ctx context.Context) {
	login.mutex.Lock()
	token := login.saved.Token
	login.mutex.Unlock()

	err := login.lavalink.UseLoginToken(ctx, token)
	if err != nil {
		slog.Warn("YouTube didn't accept Lavalink's account", "error", err)
	}
	login.mutex.Lock()
	defer login.mutex.Unlock()
	login.isRefused, login.checkedAt = err != nil, time.Now()
}

// keep saves a token that works, or none.
func (login *Login) keep(token string) error {
	login.mutex.Lock()
	defer login.mutex.Unlock()
	login.saved, login.isRefused, login.checkedAt = savedLogin{Token: token}, false, time.Now()
	return jsonfile.Write(login.path, login.saved)
}

// wait saves the code until someone has entered it.
func (login *Login) wait(code Code) error {
	login.mutex.Lock()
	defer login.mutex.Unlock()
	login.saved.Code, login.saved.CodeEnds = &code, time.Now().Add(codeLasts)
	return jsonfile.Write(login.path, login.saved)
}

func (login *Login) waitForCode(ctx context.Context, old Code) (Code, error) {
	ctx, cancel := context.WithTimeout(ctx, codeWait)
	defer cancel()
	for {
		if code, err := login.lastCode(); err == nil && code != old {
			return code, nil
		}
		select {
		case <-time.After(codeLook):
		case <-ctx.Done():
			return Code{}, ErrNoCode
		}
	}
}

func (login *Login) lastCode() (Code, error) {
	log, err := os.ReadFile(login.logPath)
	if err != nil {
		return Code{}, err
	}
	codes := codePattern.FindAllSubmatch(log, -1)
	if len(codes) == 0 {
		return Code{}, ErrNoCode
	}
	last := codes[len(codes)-1]
	return Code{Address: string(last[1]), Text: string(last[2])}, nil
}
