package ytmusic

import (
	"slices"
	"testing"
	"time"
)

func TestSmallTextsAreSorted(t *testing.T) {
	for words, isRight := range map[string]func(details) bool{
		"3:45":                func(found details) bool { return found.lengthMs == 225_000 },
		"1:02:03":             func(found details) bool { return found.lengthMs == 3_723_000 },
		"1 hr 5 min":          func(found details) bool { return found.lengthMs == 3_900_000 },
		"19 min":              func(found details) bool { return found.lengthMs == 1_140_000 },
		"2015":                func(found details) bool { return found.year == 2015 },
		"1,204 songs":         func(found details) bool { return found.songCount == 1204 },
		"Jun 21, 2024":        func(found details) bool { return found.publishedOn == "2024-06-21" },
		"5 hours, 47 minutes": func(found details) bool { return found.artists == nil },
		"540M plays":          func(found details) bool { return found.artists == nil },
		"3.94M subscribers":   func(found details) bool { return found.artists == nil },
		"EP":                  func(found details) bool { return found.kind == "EP" },
		"The 1975":            func(found details) bool { return slices.Equal(found.artists, []string{"The 1975"}) },
		"Simon & Garfunkel":   func(found details) bool { return len(found.artists) == 1 },
		"A, B & C":            func(found details) bool { return slices.Equal(found.artists, []string{"A", "B", "C"}) },
	} {
		var found details
		found.read(node{map[string]any{"runs": []any{map[string]any{"text": words}}}})
		if !isRight(found) {
			t.Errorf("%q was read as %+v", words, found)
		}
	}
}

func TestDaysWithoutAYearAreInThePast(t *testing.T) {
	now := time.Date(2027, time.January, 5, 12, 0, 0, 0, time.UTC)
	for words, want := range map[string]string{
		"Dec 28": "2026-12-28",
		"Jan 5":  "2027-01-05",
		"3d ago": "2027-01-02",
		"2w ago": "2026-12-22",
		"5h ago": "2027-01-05",
	} {
		if day, _ := dayFrom(words, now); day != want {
			t.Errorf("%q is %s, not %s", words, day, want)
		}
	}
}

func TestAServiceIsNobodysName(t *testing.T) {
	for _, service := range []string{"YouTube Music", "YouTube Charts", "YouTube"} {
		var found details
		found.read(node{map[string]any{"runs": []any{
			map[string]any{"text": "Playlist"}, map[string]any{"text": " • "},
			map[string]any{"text": service}, map[string]any{"text": " • "},
			map[string]any{"text": "100 songs"},
		}}})
		if len(found.artists) != 0 || found.songCount != 100 {
			t.Errorf("%s: got %+v", service, found)
		}
	}
}
