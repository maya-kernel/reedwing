// Package tidal plays songs in lossless quality from the host's own Tidal account. A
// separate program, hifi-api, talks to Tidal. It runs in a container of its own, and a
// small keeper there signs it in.
package tidal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	lookEvery = 30 * time.Second
	// How often to look while someone is signing in.
	lookWhileWaiting = 2 * time.Second
	lookTimeout      = 3 * time.Second
	// The keeper waits for Tidal's answer before it gives its own.
	signInTimeout = 20 * time.Second

	// One song can be missing for many reasons. So many in a row are about the account.
	maxRefusalsInARow = 3
	restAfterRefusals = 30 * time.Minute
	restWhenBusy      = 5 * time.Minute

	maxAnswerBytes = 4 << 20

	signInPrefix = "https://link.tidal.com/"
)

// ErrNoAddress means Tidal gave no address to sign in at.
var ErrNoAddress = errors.New("Tidal gave no address to sign in at")

// AccountState is what the admin page may know about the account.
type AccountState struct {
	// IsPossible is false when the container isn't running.
	IsPossible bool `json:"isPossible"`
	IsSignedIn bool `json:"isSignedIn"`
	// IsRefused means Tidal doesn't play songs in lossless for this account.
	IsRefused bool   `json:"isRefused"`
	Country   string `json:"country,omitempty"`
	// SignInAddress is only there while Tidal waits for someone to sign in.
	SignInAddress string `json:"signInAddress,omitempty"`
}

// Account is the host's Tidal account. Its tokens stay in the other container. It is safe
// for concurrent use.
type Account struct {
	keeperURL string
	http      *http.Client
	// hasStarted ends the pause between two looks.
	hasStarted chan struct{}

	mutex        sync.Mutex
	state        AccountState
	refusals     int
	restingUntil time.Time
}

// NewAccount asks the keeper at this address. An empty one means there is none.
func NewAccount(keeperURL string) *Account {
	return &Account{keeperURL: keeperURL, http: &http.Client{}, hasStarted: make(chan struct{}, 1)}
}

// Run keeps an eye on the account until the context ends.
func (account *Account) Run(ctx context.Context) {
	if account.keeperURL == "" {
		return
	}
	for {
		account.look(ctx)
		pause := lookEvery
		if account.State().SignInAddress != "" {
			pause = lookWhileWaiting
		}
		select {
		case <-time.After(pause):
		case <-account.hasStarted:
		case <-ctx.Done():
			return
		}
	}
}

// State says how things are.
func (account *Account) State() AccountState {
	account.mutex.Lock()
	defer account.mutex.Unlock()
	return account.state
}

// SignIn makes Tidal wait for someone to sign in at the address that State then has.
func (account *Account) SignIn(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, signInTimeout)
	defer cancel()
	if err := account.ask(ctx, http.MethodPost, "/sign-in"); err != nil {
		return err
	}
	if account.State().SignInAddress == "" {
		return ErrNoAddress
	}

	select {
	case account.hasStarted <- struct{}{}:
	default:
	}
	return nil
}

// End signs out, or stops waiting for someone to sign in.
func (account *Account) End(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, signInTimeout)
	defer cancel()
	return account.ask(ctx, http.MethodDelete, "/sign-in")
}

func (account *Account) look(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, lookTimeout)
	defer cancel()
	if err := account.ask(ctx, http.MethodGet, "/state"); err != nil {
		account.mutex.Lock()
		defer account.mutex.Unlock()
		account.state = AccountState{}
	}
}

// ask calls the keeper, which always answers with how things are afterwards.
func (account *Account) ask(ctx context.Context, method, path string) error {
	request, err := http.NewRequestWithContext(ctx, method, account.keeperURL+path, nil)
	if err != nil {
		return err
	}
	response, err := account.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Tidal's keeper answered %d", response.StatusCode)
	}

	var answer struct {
		IsSignedIn    bool   `json:"isSignedIn"`
		Country       string `json:"country"`
		SignInAddress string `json:"signInAddress"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, response.Body, maxAnswerBytes)).Decode(&answer); err != nil {
		return fmt.Errorf("read the keeper's answer: %w", err)
	}
	// The page makes a link of it.
	if !strings.HasPrefix(answer.SignInAddress, signInPrefix) {
		answer.SignInAddress = ""
	}
	account.change(AccountState{
		IsPossible:    true,
		IsSignedIn:    answer.IsSignedIn,
		Country:       answer.Country,
		SignInAddress: answer.SignInAddress,
	})
	return nil
}

func (account *Account) change(state AccountState) {
	account.mutex.Lock()
	defer account.mutex.Unlock()

	// Somebody has signed in or out, so what was said about the old account is over.
	hasEnded := account.state.SignInAddress != "" && state.SignInAddress == ""
	if hasEnded || !state.IsSignedIn {
		account.refusals, account.restingUntil = 0, time.Time{}
	} else {
		state.IsRefused = account.state.IsRefused
	}
	account.state = state
}

// canPlay says whether it makes sense to ask Tidal for a song.
func (account *Account) canPlay() bool {
	account.mutex.Lock()
	defer account.mutex.Unlock()
	return account.state.IsSignedIn && time.Now().After(account.restingUntil)
}

// note remembers how Tidal treated the account. A refused one is asked for much less.
func (account *Account) note(err error) {
	account.mutex.Lock()
	defer account.mutex.Unlock()

	switch {
	case err == nil:
		account.refusals, account.state.IsRefused = 0, false
	case errors.Is(err, errTooMany):
		account.restingUntil = time.Now().Add(restWhenBusy)
	case errors.Is(err, errRefused):
		account.refusals++
		if account.refusals < maxRefusalsInARow {
			return
		}
		if !account.state.IsRefused {
			slog.Warn("Tidal doesn't play songs in lossless for this account", "error", err)
		}
		account.state.IsRefused = true
		account.restingUntil = time.Now().Add(restAfterRefusals)
	}
}
