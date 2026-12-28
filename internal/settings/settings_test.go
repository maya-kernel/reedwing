package settings

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/maya-kernel/reedwing/internal/ability"
)

func TestAFileFromBeforeASettingExisted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"maxListeners": 3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path, Settings{MaxListeners: 5, HasWeeklyUpdates: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Current(); got.MaxListeners != 3 || !got.HasWeeklyUpdates {
		t.Errorf("read %+v", got)
	}
}

func TestARemovedAbilityIsForgotten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"abilitiesOff": ["teleport", "radio"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path, Settings{PublicAddress: "https://music.example.com", MaxListeners: 5, CacheMegabytes: 2048})
	if err != nil {
		t.Fatal(err)
	}
	if off := store.Current().AbilitiesOff; !slices.Equal(off, []ability.Ability{ability.Radio}) {
		t.Errorf("switched off: %v", off)
	}
	if _, err := store.Save(store.Current()); err != nil {
		t.Errorf("can't save any more: %v", err)
	}
}

func TestSave(t *testing.T) {
	good := Settings{PublicAddress: "https://music.example.com", MaxListeners: 5, CacheMegabytes: 2048}
	cases := map[string]struct {
		edit func(*Settings)
		want error
	}{
		"good":                {func(*Settings) {}, nil},
		"home address":        {func(s *Settings) { s.PublicAddress = " http://192.168.1.20:26800/ " }, nil},
		"no scheme":           {func(s *Settings) { s.PublicAddress = "music.example.com" }, ErrAddress},
		"another scheme":      {func(s *Settings) { s.PublicAddress = "javascript://music.example.com" }, ErrAddress},
		"with a path":         {func(s *Settings) { s.PublicAddress = "https://example.com/music" }, ErrAddress},
		"with a login":        {func(s *Settings) { s.PublicAddress = "https://me@example.com" }, ErrAddress},
		"nobody may listen":   {func(s *Settings) { s.MaxListeners = 0 }, ErrListeners},
		"too many listeners":  {func(s *Settings) { s.MaxListeners = 101 }, ErrListeners},
		"no space":            {func(s *Settings) { s.CacheMegabytes = 0 }, ErrCache},
		"one ability off":     {func(s *Settings) { s.AbilitiesOff = []ability.Ability{ability.Radio} }, nil},
		"an unknown ability":  {func(s *Settings) { s.AbilitiesOff = []ability.Ability{"teleport"} }, ability.ErrUnknown},
		"more than any drive": {func(s *Settings) { s.CacheMegabytes = 1 << 40 }, ErrCache},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			store, err := Open(path, good)
			if err != nil {
				t.Fatal(err)
			}
			wanted := good
			test.edit(&wanted)

			saved, err := store.Save(wanted)
			if !errors.Is(err, test.want) {
				t.Fatalf("got %v", err)
			}
			if err != nil {
				saved = good
			}
			reopened, err := Open(path, good)
			if err != nil || !reflect.DeepEqual(reopened.Current(), saved) || !reflect.DeepEqual(store.Current(), saved) {
				t.Fatalf("kept %+v, then %+v, %v", store.Current(), reopened.Current(), err)
			}
		})
	}
}
