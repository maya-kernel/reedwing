package keeper

import (
	"context"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testPart = "program"
	// The test runs itself as the program that is kept.
	behaviourVariable = "KEPT_PROGRAM_BEHAVIOUR"
	patience          = 20 * time.Second

	testFlags = "--sun-misc-unsafe-memory-access=allow --enable-native-access=ALL-UNNAMED -jar "
)

func TestMain(m *testing.M) {
	switch os.Getenv(behaviourVariable) {
	case "":
		os.Exit(m.Run())
	case "run":
		time.Sleep(time.Minute)
	}
	os.Exit(1)
}

// addVersion does what Reedwing does to have a version run.
func addVersion(t *testing.T, folder, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(folder, testPart, version), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, testPart, VersionFile), []byte(version), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (keeper *Keeper) currentStatus(t *testing.T) Status {
	t.Helper()
	answer := httptest.NewRecorder()
	keeper.ServeHTTP(answer, httptest.NewRequest("GET", "/", nil))
	var status Status
	if err := json.NewDecoder(answer.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

func (keeper *Keeper) waitFor(t *testing.T, version string, isRunning bool) {
	t.Helper()
	deadline := time.Now().Add(patience)
	for time.Now().Before(deadline) {
		status := keeper.currentStatus(t)
		if status.IsRunning == isRunning && status.Versions[testPart] == version {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("never got to %s, ended with %+v", version, keeper.currentStatus(t))
}

func TestRunSwitchesVersions(t *testing.T) {
	folder := t.TempDir()
	keeper := newKeeper(folder, program{
		included: Versions{testPart: "1.0.0"},
		launch: func(versions Versions) startup {
			behaviour := "run"
			if versions[testPart] == "1.2.0" {
				behaviour = "stop"
			}
			return startup{program: os.Args[0], environment: []string{behaviourVariable + "=" + behaviour}}
		},
	})
	keeper.lookEvery, keeper.restartPause = 10*time.Millisecond, 100*time.Millisecond

	ctx, stop := context.WithCancel(t.Context())
	hasEnded := make(chan struct{})
	go func() {
		defer close(hasEnded)
		keeper.Run(ctx)
	}()
	defer func() {
		stop()
		<-hasEnded
	}()

	keeper.waitFor(t, "1.0.0", true)
	addVersion(t, folder, "1.1.0")
	keeper.waitFor(t, "1.1.0", true)

	addVersion(t, folder, "1.2.0")
	keeper.waitFor(t, "1.2.0", false)
	addVersion(t, folder, "1.1.0")
	keeper.waitFor(t, "1.1.0", true)

	if err := os.Remove(filepath.Join(folder, testPart, VersionFile)); err != nil {
		t.Fatal(err)
	}
	keeper.waitFor(t, "1.0.0", true)
}

func TestWantedVersions(t *testing.T) {
	for name, test := range map[string]struct {
		content string
		folder  string
		want    string
	}{
		"nothing added":             {"", "", "2.0.0"},
		"a newer one":               {"2.1.0\n", "2.1.0", "2.1.0"},
		"one older than the image":  {"1.9.0", "1.9.0", "2.0.0"},
		"one whose folder is gone":  {"2.1.0", "", "2.0.0"},
		"something else":            {"../2.1.0", "", "2.0.0"},
		"a version with two digits": {"2.10.0", "2.10.0", "2.10.0"},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			if err := os.MkdirAll(filepath.Join(folder, testPart, test.folder), 0o755); err != nil {
				t.Fatal(err)
			}
			if test.content != "" {
				path := filepath.Join(folder, testPart, VersionFile)
				if err := os.WriteFile(path, []byte(test.content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			keeper := newKeeper(folder, program{included: Versions{testPart: "2.0.0"}})
			if got := keeper.wantedVersions(); !maps.Equal(got, Versions{testPart: test.want}) {
				t.Errorf("wants %v", got)
			}
		})
	}
}

func TestPrograms(t *testing.T) {
	included := Versions{Lavalink: "4.3.0", Plugin: "1.18.2"}
	lavalink := lavalinkProgram("/programs", included)
	start := func(versions Versions) string {
		startup := lavalink.launch(versions)
		text := strings.Join(append(startup.arguments, startup.environment...), " ")
		return filepath.ToSlash(text)
	}

	own := start(included)
	if own != testFlags+"/opt/Lavalink/Lavalink.jar LAVALINK_PLUGINSDIR=/opt/youtube-plugin" {
		t.Errorf("starts the included version with %s", own)
	}
	added := start(Versions{Lavalink: "4.4.0", Plugin: "1.19.0"})
	if added != testFlags+
		"/programs/lavalink/4.4.0/Lavalink.jar LAVALINK_PLUGINSDIR=/programs/youtube-plugin/1.19.0" {
		t.Errorf("starts the added version with %s", added)
	}

	cipher := cipherProgram("/programs", Versions{Cipher: "20261215.060650"})
	if got := filepath.ToSlash(cipher.launch(Versions{Cipher: "20270101.000000"}).program); got !=
		"/programs/yt-cipher/20270101.000000/server" {
		t.Errorf("starts the added cipher with %s", got)
	}
}

func TestOpenNeedsTheIncludedVersion(t *testing.T) {
	t.Setenv("INCLUDED_YT_CIPHER", "")
	if _, err := Open(Cipher, t.TempDir()); err == nil {
		t.Error("opened without knowing the version")
	}
	t.Setenv("INCLUDED_YT_CIPHER", "20261215.060650")
	if _, err := Open(Cipher, t.TempDir()); err != nil {
		t.Error(err)
	}
	if _, err := Open("something", t.TempDir()); err == nil {
		t.Error("opened a program that doesn't exist")
	}
}
