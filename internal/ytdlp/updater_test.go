package ytdlp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/maya-kernel/reedwing/internal/releases"
	"github.com/maya-kernel/reedwing/internal/updates"
)

const includedVersion = "2026.12.12"

type fakeTools struct {
	newest     string
	age        time.Duration
	installErr error
	songErr    error
	brokenCopy string
}

func (fake fakeTools) Newest(context.Context) (releases.Release, error) {
	if fake.newest == "" {
		return releases.Release{}, errors.New("no connection")
	}
	return releases.Release{Version: fake.newest, Published: time.Now().Add(-fake.age)}, nil
}

func (fake fakeTools) Install(_ context.Context, _, folder string) error {
	return errors.Join(os.MkdirAll(folder, 0o700), fake.installErr)
}

func (fake fakeTools) Version(_ context.Context, installed *installation) string {
	if installed.folder == "" {
		return includedVersion
	}
	if installed.version == fake.brokenCopy {
		return ""
	}
	return installed.version
}

func (fake fakeTools) PlayTestSong(context.Context, *installation) error {
	return fake.songErr
}

func folders(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestUpdate(t *testing.T) {
	cases := map[string]struct {
		tools       fakeTools
		minAge      time.Duration
		wantResult  updates.Result
		wantVersion string
		wantFolders int
	}{
		"a newer version":  {fakeTools{newest: "2027.1.5"}, 0, updates.Updated, "2027.1.5", 1},
		"the same version": {fakeTools{newest: includedVersion}, 0, updates.AlreadyNewest, includedVersion, 0},
		"an older version": {fakeTools{newest: "2026.9.27"}, 0, updates.AlreadyNewest, includedVersion, 0},
		"a version from yesterday": {
			fakeTools{newest: "2027.1.5", age: 24 * time.Hour}, 48 * time.Hour, updates.TooNew, includedVersion, 0,
		},
		"a version from last week": {
			fakeTools{newest: "2027.1.5", age: 7 * 24 * time.Hour}, 48 * time.Hour, updates.Updated, "2027.1.5", 1,
		},
		"no connection": {fakeTools{}, 0, updates.Failed, includedVersion, 0},
		"a broken version": {
			fakeTools{newest: "2027.1.5", songErr: errors.New("no sound")}, 0, updates.Broken, includedVersion, 0,
		},
		"a failed install": {
			fakeTools{newest: "2027.1.5", installErr: errors.New("disk full")}, 0, updates.Failed, includedVersion, 0,
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			folder := filepath.Join(t.TempDir(), "yt-dlp")
			updater, err := newUpdater(New("yt-dlp"), folder, test.tools)
			if err != nil {
				t.Fatal(err)
			}

			result, err := updater.Update(t.Context(), test.minAge)
			if version := updater.Version(t.Context()); result != test.wantResult || version != test.wantVersion {
				t.Fatalf("ended as %q with %s, %v", result, version, err)
			}
			if found := folders(t, folder); len(found) != test.wantFolders {
				t.Fatalf("left %v", found)
			}
		})
	}
}

func TestStartUsesTheNewestCopyThatRuns(t *testing.T) {
	folder := t.TempDir()
	for _, name := range []string{"2026.1.1", "2027.1.5", "2027.2.20", "2027.10.1", unfinishedFolder} {
		if err := os.Mkdir(filepath.Join(folder, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	updater, err := newUpdater(New("yt-dlp"), folder, fakeTools{brokenCopy: "2027.10.1"})
	if err != nil {
		t.Fatal(err)
	}
	if version := updater.Version(t.Context()); version != "2027.2.20" {
		t.Fatalf("uses %s", version)
	}
	if found := folders(t, folder); len(found) != 1 || found[0] != "2027.2.20" {
		t.Fatalf("kept %v", found)
	}
}
