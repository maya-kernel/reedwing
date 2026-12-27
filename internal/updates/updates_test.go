package updates

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// fakeProgram remembers how young versions could be each time.
type fakeProgram struct {
	result Result
	ages   []time.Duration
	during func()
}

func (*fakeProgram) Version(context.Context) string { return "1.0.0" }

func (fake *fakeProgram) Update(_ context.Context, minAge time.Duration) (Result, error) {
	fake.ages = append(fake.ages, minAge)
	if fake.during != nil {
		fake.during()
	}
	if fake.result == Failed {
		return Failed, errors.New("offline")
	}
	return fake.result, nil
}

type fixture struct {
	options       Options
	first, second *fakeProgram
	byHand        *fakeProgram
	isWeekly      bool
	isInUse       bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	fixture := &fixture{
		first:    &fakeProgram{result: AlreadyNewest},
		second:   &fakeProgram{result: AlreadyNewest},
		byHand:   &fakeProgram{result: AlreadyNewest},
		isWeekly: true,
	}
	fixture.options = Options{
		Path: filepath.Join(t.TempDir(), "updates.json"),
		Parts: []Part{
			{Name: "first", Program: fixture.first},
			{Name: "second", Program: fixture.second},
			{Name: "by hand", Program: fixture.byHand, IsOnlyByHand: true},
		},
		IsWeekly: func() bool { return fixture.isWeekly },
		IsInUse:  func() bool { return fixture.isInUse },
	}
	return fixture
}

// run lets the updates go on for a while, on a clock that needs no real time.
func (fixture *fixture) run(t *testing.T, length time.Duration, during func(*Updates)) *Updates {
	t.Helper()
	updates, err := Open(fixture.options)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	go updates.Run(ctx)
	synctest.Wait()
	if during != nil {
		during(updates)
	}
	time.Sleep(length)
	stop()
	synctest.Wait()
	return updates
}

func (fixture *fixture) counts() []int {
	return []int{len(fixture.first.ages), len(fixture.second.ages), len(fixture.byHand.ages)}
}

func TestWeeklyUpdates(t *testing.T) {
	const day = 24 * time.Hour
	for name, test := range map[string]struct {
		change func(*fixture)
		length time.Duration
		want   []int
	}{
		"before the first week is over": {nil, 6 * day, []int{0, 0, 0}},
		"after a week":                  {nil, 8 * day, []int{1, 1, 0}},
		"after two weeks":               {nil, 15 * day, []int{2, 2, 0}},
		"switched off":                  {func(f *fixture) { f.isWeekly = false }, 15 * day, []int{0, 0, 0}},
		"while someone listens":         {func(f *fixture) { f.isInUse = true }, 15 * day, []int{0, 0, 0}},
		"with a version that is too new": {
			func(f *fixture) { f.second.result = TooNew }, 7*day + 36*time.Hour, []int{2, 2, 0},
		},
		"without a connection": {
			func(f *fixture) { f.first.result = Failed }, 7*day + 36*time.Hour, []int{2, 2, 0},
		},
		"when someone starts listening": {
			func(f *fixture) { f.first.during = func() { f.isInUse = true } }, 15 * day, []int{1, 0, 0},
		},
		"when someone listens for a moment": {
			func(f *fixture) {
				f.first.during = func() {
					f.isInUse = len(f.first.ages) == 1
					time.AfterFunc(5*time.Minute, func() { f.isInUse = false })
				}
			}, 7*day + 3*time.Hour, []int{2, 1, 0},
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fixture := newFixture(t)
				if test.change != nil {
					test.change(fixture)
				}
				fixture.run(t, test.length, nil)
				if counts := fixture.counts(); !slices.Equal(counts, test.want) {
					t.Errorf("updated %v times", counts)
				}
				for _, age := range fixture.first.ages {
					if age != minAge {
						t.Errorf("accepted versions of %v", age)
					}
				}
			})
		})
	}
}

func TestABrokenPartGetsASecondChance(t *testing.T) {
	for name, test := range map[string]struct {
		first, second Result
		want          []int
	}{
		"after another was updated": {Broken, Updated, []int{2, 1, 1}},
		"not when nothing changed":  {Broken, AlreadyNewest, []int{1, 1, 1}},
		"not when it was the last":  {Updated, Broken, []int{1, 1, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fixture := newFixture(t)
				fixture.first.result, fixture.second.result = test.first, test.second
				fixture.run(t, time.Hour, (*Updates).Start)
				if counts := fixture.counts(); !slices.Equal(counts, test.want) {
					t.Errorf("updated %v times", counts)
				}
			})
		})
	}
}

func TestTheWeekGoesOnAfterARestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newFixture(t)
		fixture.run(t, 4*24*time.Hour, nil)
		fixture.run(t, 4*24*time.Hour, nil)
		if counts := fixture.counts(); !slices.Equal(counts, []int{1, 1, 0}) {
			t.Errorf("updated %v times", counts)
		}
	})
}

func TestStartUpdatesEverythingAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newFixture(t)
		fixture.isInUse, fixture.isWeekly = true, false
		fixture.second.result = Broken
		fixture.first.during = func() { time.Sleep(time.Minute) }

		updates := fixture.run(t, time.Hour, func(updates *Updates) {
			updates.Start()
			updates.Start()
			synctest.Wait()
			state := updates.State(t.Context())
			if !state.IsRunning || !state.Parts[0].IsUpdating || state.Parts[1].IsUpdating || !state.CheckedAt.IsZero() {
				t.Errorf("while updating: %+v", state)
			}
		})

		if counts := fixture.counts(); !slices.Equal(counts, []int{1, 1, 1}) || fixture.byHand.ages[0] != 0 {
			t.Errorf("updated %v times, by hand with %v", counts, fixture.byHand.ages)
		}
		state := updates.State(t.Context())
		if state.IsRunning || state.CheckedAt.IsZero() || state.Parts[1].Result != Broken || !state.Parts[2].IsOnlyByHand {
			t.Errorf("afterwards: %+v", state)
		}

		reopened, err := Open(fixture.options)
		if err != nil {
			t.Fatal(err)
		}
		if again := reopened.State(t.Context()); !again.CheckedAt.Equal(state.CheckedAt) || again.Parts[1].Result != Broken {
			t.Errorf("after a restart: %+v", again)
		}
	})
}
