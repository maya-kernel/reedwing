package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Account lends the cookies of a YouTube account.
type Account interface {
	// Copy returns a file for one run, or an empty path when there is no account.
	Copy() (path string, remove func(), err error)
	// Report says whether YouTube accepted the cookies.
	Report(wereAccepted bool)
}

// UseAccount sets the account for songs that need one. Call it before anything is
// fetched.
func (program *Program) UseAccount(account Account) {
	program.account = account
}

type fetcher func(installed *installation) (io.ReadCloser, int64, error)

// open only uses the account for songs that need one: YouTube can block an account that
// fetches a lot.
func (program *Program) open(fetch fetcher) (io.ReadCloser, int64, error) {
	installed := program.current.Load()
	output, size, err := fetch(installed)
	if err == nil || program.account == nil || !needsAccount(err.Error()) {
		return output, size, err
	}
	cookiePath, remove, copyErr := program.account.Copy()
	if copyErr != nil || cookiePath == "" {
		return nil, 0, errors.Join(err, copyErr)
	}

	output, size, err = fetch(installed.withCookies(cookiePath))
	if err != nil {
		remove()
		if isRefusal(err.Error()) {
			program.account.Report(false)
		}
		return nil, 0, err
	}
	program.account.Report(true)
	return borrowedOutput{output, remove}, size, nil
}

// CheckAccount finds out whether YouTube accepts the cookies there are.
func (program *Program) CheckAccount(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	cookiePath, remove, err := program.account.Copy()
	if err != nil || cookiePath == "" {
		return err
	}
	defer remove()

	installed := program.current.Load().withCookies(cookiePath)
	command := installed.start(ctx, "--ignore-config", "--simulate", "--no-playlist", "--", videoAddress+testVideoID)
	remarks, err := command.CombinedOutput()
	isRefused := isRefusal(string(remarks))
	if err != nil && !isRefused {
		return fmt.Errorf("check the YouTube account: %w: %s", err, lastLine(string(remarks)))
	}
	program.account.Report(!isRefused)
	return nil
}

func (installation installation) withCookies(path string) *installation {
	installation.cookiePath = path
	return &installation
}

// needsAccount recognises what yt-dlp says about songs that only play for some of the
// people who are signed in.
func needsAccount(remark string) bool {
	return containsAny(remark, "Sign in ", "--cookies", "members-only", "channel's members")
}

// isRefusal recognises that YouTube treats the cookies as if nobody was signed in. A song
// for members can fail without that.
func isRefusal(remark string) bool {
	return containsAny(remark, "Sign in to confirm", "cookies are no longer valid")
}

func containsAny(text string, parts ...string) bool {
	return slices.ContainsFunc(parts, func(part string) bool { return strings.Contains(text, part) })
}

// borrowedOutput gives the cookies back after yt-dlp has ended, which is when it writes
// to their file for the last time.
type borrowedOutput struct {
	io.ReadCloser
	remove func()
}

func (output borrowedOutput) Close() error {
	defer output.remove()
	return output.ReadCloser.Close()
}
