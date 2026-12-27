// Package checkup finds out whether the parts Reedwing depends on work.
package checkup

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/lavalink"
	"github.com/maya-kernel/reedwing/internal/tidal"
	"github.com/maya-kernel/reedwing/internal/ytdlp"
)

const pingTimeout = 2 * time.Second

// Parts says which of the helpers work.
type Parts struct {
	// Lavalink and Cipher together start songs quickly. Without them yt-dlp does it,
	// in about ten seconds.
	Lavalink bool `json:"lavalink"`
	Cipher   bool `json:"cipher"`
}

// TestResult says which ways to play a song work.
type TestResult struct {
	Quick    bool `json:"quick"`
	Prepared bool `json:"prepared"`
	// Lossless is left out when nobody is signed in to Tidal.
	Lossless *bool `json:"lossless,omitempty"`
}

// Checkup asks the helpers how they are.
type Checkup struct {
	lavalink  *lavalink.Client
	cipherURL string
	prepared  ytdlp.AudioSource
	account   *tidal.Account
	lossless  *tidal.Source
}

// New makes a checkup. An empty cipherURL means there is no cipher to look at.
func New(
	lavalink *lavalink.Client, cipherURL string, prepared ytdlp.AudioSource, account *tidal.Account, lossless *tidal.Source,
) *Checkup {
	return &Checkup{lavalink: lavalink, cipherURL: cipherURL, prepared: prepared, account: account, lossless: lossless}
}

// Parts looks whether the helpers answer.
func (checkup *Checkup) Parts(ctx context.Context) Parts {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	var parts Parts
	var pings sync.WaitGroup
	pings.Go(func() { parts.Lavalink = checkup.lavalink.Ping(ctx) == nil })
	pings.Go(func() { parts.Cipher = checkup.cipherURL == "" || Ping(ctx, checkup.cipherURL) == nil })
	pings.Wait()
	return parts
}

// PlayTestSong tries every way to play a song.
func (checkup *Checkup) PlayTestSong(ctx context.Context) TestResult {
	var quickErr, preparedErr, losslessErr error
	hasLossless := checkup.account.State().IsSignedIn
	var tests sync.WaitGroup
	tests.Go(func() { quickErr = ytdlp.PlayTestSong(ctx, checkup.lavalink) })
	tests.Go(func() { preparedErr = ytdlp.PlayTestSong(ctx, checkup.prepared) })
	if hasLossless {
		tests.Go(func() { losslessErr = checkup.lossless.PlayTestSong(ctx) })
	}
	tests.Wait()

	if quickErr != nil || preparedErr != nil || losslessErr != nil {
		slog.Warn("the test song had problems", "lavalink", quickErr, "yt-dlp", preparedErr, "Tidal", losslessErr)
	}
	result := TestResult{Quick: quickErr == nil, Prepared: preparedErr == nil}
	if hasLossless {
		isWorking := losslessErr == nil
		result.Lossless = &isWorking
	}
	return result
}

// Ping fails unless a program answers at the address.
func Ping(ctx context.Context, address string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d", address, response.StatusCode)
	}
	return nil
}
