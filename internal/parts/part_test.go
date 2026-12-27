package parts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/maya-kernel/reedwing/internal/keeper"
	"github.com/maya-kernel/reedwing/internal/releases"
	"github.com/maya-kernel/reedwing/internal/updates"
)

const (
	testName        = "program"
	includedVersion = "1.0.0"
	newVersion      = "1.1.0"
)

// fakeKeeper runs whatever the shared folder says, at once.
type fakeKeeper struct {
	shelf shelf
	// broken is a version that doesn't start.
	broken string
}

func (fake fakeKeeper) running() string {
	if chosen := fake.shelf.chosen(); chosen != "" {
		return chosen
	}
	return includedVersion
}

func (fake fakeKeeper) ServeHTTP(writer http.ResponseWriter, _ *http.Request) {
	version := fake.running()
	json.NewEncoder(writer).Encode(keeper.Status{
		Versions: keeper.Versions{testName: version}, IsRunning: version != fake.broken,
	})
}

type situation struct {
	newest    string
	age       time.Duration
	newestErr error
	fetchErr  error
	brokenOne string
	silentOne string
	isUnused  bool
}

func openPart(t *testing.T, folder string, situation situation) (*Part, fakeKeeper) {
	t.Helper()
	fake := fakeKeeper{shelf: shelf{folder: filepath.Join(folder, testName)}, broken: situation.brokenOne}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	options := Options{
		Name:         testName,
		SharedFolder: folder,
		StatusURL:    server.URL,
		Newest: func(context.Context) (releases.Release, error) {
			published := time.Now().Add(-situation.age)
			return releases.Release{Version: situation.newest, Published: published}, situation.newestErr
		},
		Fetch: func(_ context.Context, _ releases.Release, folder string) error {
			return errors.Join(os.WriteFile(filepath.Join(folder, "file"), nil, 0o644), situation.fetchErr)
		},
		Ping: func(context.Context) error { return nil },
		PlayTestSong: func(context.Context) error {
			if fake.running() == situation.silentOne {
				return errors.New("no sound")
			}
			return nil
		},
		CanPlay: func() bool { return !situation.isUnused },
	}
	part, err := Open(options)
	if err != nil {
		t.Fatal(err)
	}
	part.lookEvery, part.startTimeout = time.Millisecond, 200*time.Millisecond
	return part, fake
}

func filesIn(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestUpdate(t *testing.T) {
	added := []string{newVersion, keeper.VersionFile}
	for name, test := range map[string]struct {
		situation   situation
		minAge      time.Duration
		wantResult  updates.Result
		wantVersion string
		wantFiles   []string
	}{
		"a newer version":    {situation{newest: newVersion}, 0, updates.Updated, newVersion, added},
		"the same version":   {situation{newest: includedVersion}, 0, updates.AlreadyNewest, includedVersion, nil},
		"an older version":   {situation{newest: "0.9.0"}, 0, updates.AlreadyNewest, includedVersion, nil},
		"one from yesterday": {situation{newest: newVersion, age: 24 * time.Hour}, 48 * time.Hour, updates.TooNew, includedVersion, nil},
		"one from last week": {situation{newest: newVersion, age: 168 * time.Hour}, 48 * time.Hour, updates.Updated, newVersion, added},
		"no connection":      {situation{newestErr: errors.New("offline")}, 0, updates.Failed, includedVersion, nil},
		"a failed download":  {situation{newest: newVersion, fetchErr: errors.New("cut")}, 0, updates.Failed, includedVersion, nil},
		"one without sound":  {situation{newest: newVersion, silentOne: newVersion}, 0, updates.Broken, includedVersion, nil},
		"one that crashes":   {situation{newest: newVersion, brokenOne: newVersion}, 0, updates.Broken, includedVersion, nil},
		"an unused program":  {situation{newest: newVersion, isUnused: true}, 0, updates.NotInUse, includedVersion, nil},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			part, _ := openPart(t, folder, test.situation)

			result, err := part.Update(t.Context(), test.minAge)
			if version := part.Version(t.Context()); result != test.wantResult || version != test.wantVersion {
				t.Fatalf("ended as %q with %s, %v", result, version, err)
			}
			if files := filesIn(t, filepath.Join(folder, testName)); !slices.Equal(files, test.wantFiles) {
				t.Fatalf("left %v", files)
			}
		})
	}
}

func TestUpdateGoesBackToTheVersionFromBefore(t *testing.T) {
	folder := t.TempDir()
	part, _ := openPart(t, folder, situation{newest: newVersion})
	if result, err := part.Update(t.Context(), 0); result != updates.Updated {
		t.Fatal(result, err)
	}

	part, _ = openPart(t, folder, situation{newest: "1.2.0", silentOne: "1.2.0"})
	if result, err := part.Update(t.Context(), 0); result != updates.Broken || part.Version(t.Context()) != newVersion {
		t.Fatalf("ended as %q with %s, %v", result, part.Version(t.Context()), err)
	}

	part, _ = openPart(t, folder, situation{newest: "1.3.0"})
	if result, err := part.Update(t.Context(), 0); result != updates.Updated {
		t.Fatal(result, err)
	}
	if files := filesIn(t, filepath.Join(folder, testName)); !slices.Equal(files, []string{"1.3.0", keeper.VersionFile}) {
		t.Fatalf("left %v", files)
	}
}

func TestStoppingWhileTryingAVersion(t *testing.T) {
	folder := t.TempDir()
	part, fake := openPart(t, folder, situation{newest: newVersion})
	if err := part.shelf.add(newVersion, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := part.shelf.try(newVersion); err != nil {
		t.Fatal(err)
	}

	openPart(t, folder, situation{})
	if running := fake.running(); running != includedVersion {
		t.Errorf("still runs %s, which never played a song", running)
	}
}

func TestVersionWithoutAKeeper(t *testing.T) {
	part, err := Open(Options{Name: testName, SharedFolder: t.TempDir(), StatusURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	if version := part.Version(t.Context()); version != "" {
		t.Errorf("claims to run %s", version)
	}
	if result, err := part.Update(t.Context(), 0); result != updates.Failed || err == nil {
		t.Errorf("ended as %q, %v", result, err)
	}
}
