package ytdlp

import (
	"errors"
	"io"
	"strings"
	"testing"
)

const signInRemark = "yt-dlp: exit status 1: ERROR: [youtube] abc: Sign in to confirm your age. " +
	"Use --cookies-from-browser or --cookies for the authentication."

type fakeAccount struct {
	path     string
	lent     int
	returned int
	reports  []bool
}

func (account *fakeAccount) Copy() (string, func(), error) {
	account.lent++
	return account.path, func() { account.returned++ }, nil
}

func (account *fakeAccount) Report(wereAccepted bool) {
	account.reports = append(account.reports, wereAccepted)
}

// fetchWith answers each try with the next remark; an empty one is a song.
func fetchWith(cookiePaths *[]string, remarks ...string) fetcher {
	return func(installed *installation) (io.ReadCloser, int64, error) {
		remark := remarks[len(*cookiePaths)]
		*cookiePaths = append(*cookiePaths, installed.cookiePath)
		if remark != "" {
			return nil, 0, errors.New(remark)
		}
		return io.NopCloser(strings.NewReader("song")), 4, nil
	}
}

func TestTheAccountIsOnlyForSongsThatNeedIt(t *testing.T) {
	for name, test := range map[string]struct {
		cookiePath string
		remarks    []string
		wantPaths  string
		wantReport string
		isPlaying  bool
	}{
		"an ordinary song":     {"cookies", []string{""}, "", "", true},
		"another failure":      {"cookies", []string{"yt-dlp: Video unavailable"}, "", "", false},
		"a song for adults":    {"cookies", []string{signInRemark, ""}, ",cookies", "accepted", true},
		"refused cookies":      {"cookies", []string{signInRemark, signInRemark}, ",cookies", "refused", false},
		"a song for members":   {"cookies", []string{"members-only content", "members-only content"}, ",cookies", "", false},
		"nobody has signed in": {"", []string{signInRemark}, "", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			account := &fakeAccount{path: test.cookiePath}
			program := New("yt-dlp")
			program.UseAccount(account)
			var cookiePaths []string
			output, _, err := program.open(fetchWith(&cookiePaths, test.remarks...))
			if isPlaying := err == nil; isPlaying != test.isPlaying {
				t.Fatalf("got %v", err)
			}
			if output != nil {
				output.Close()
			}

			if paths := strings.Join(cookiePaths, ","); paths != test.wantPaths {
				t.Errorf("tried with %q", paths)
			}
			if report := describe(account.reports); report != test.wantReport {
				t.Errorf("reported %q", report)
			}
			if test.cookiePath != "" && account.lent != account.returned {
				t.Errorf("lent %d copies, got %d back", account.lent, account.returned)
			}
		})
	}
}

func TestCookiesGoBeforeTheAddress(t *testing.T) {
	installed := New("yt-dlp").current.Load()
	arguments := installed.withCookies("cookies").audioCommand(t.Context(), "address", "formats").Args
	if line := strings.Join(arguments, " "); !strings.Contains(line, "--cookies cookies") || !strings.HasSuffix(line, "-- address") {
		t.Fatalf("ran %s", line)
	}
	if line := strings.Join(installed.audioCommand(t.Context(), "address", "formats").Args, " "); strings.Contains(line, "--cookies") {
		t.Fatalf("without an account, ran %s", line)
	}
}

func describe(reports []bool) string {
	if len(reports) == 0 {
		return ""
	}
	if reports[len(reports)-1] {
		return "accepted"
	}
	return "refused"
}
