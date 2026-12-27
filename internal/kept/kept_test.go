package kept

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestAnAnswerIsKeptUntilItIsOld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		answers := New[int](time.Hour, time.Minute, 10)
		asked := 0
		ask := func(context.Context) (int, error) {
			asked++
			return asked, nil
		}

		for range 3 {
			if value, err := answers.Get(t.Context(), "key", ask); value != 1 || err != nil {
				t.Fatalf("got %d, %v", value, err)
			}
		}
		time.Sleep(2 * time.Hour)
		if value, _ := answers.Get(t.Context(), "key", ask); value != 2 {
			t.Errorf("an old answer was not asked again: got %d", value)
		}
	})
}

func TestAnIncompleteAnswerIsAskedAgainSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		isEmpty := func(value string) bool { return value == "" }
		answers := New[string](12*time.Hour, time.Minute, 10).KeepBriefly(15*time.Minute, isEmpty)
		next := ""
		ask := func(context.Context) (string, error) { return next, nil }

		answers.Get(t.Context(), "key", ask)
		next = "whole"
		if value, _ := answers.Get(t.Context(), "key", ask); value != "" {
			t.Errorf("asked again at once: got %q", value)
		}
		time.Sleep(16 * time.Minute)
		answers.Get(t.Context(), "key", ask)
		next = "newer"
		time.Sleep(11 * time.Hour)
		if value, _ := answers.Get(t.Context(), "key", ask); value != "whole" {
			t.Errorf("got %q", value)
		}
	})
}

func TestAFailureKeepsTheOldAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		answers := New[string](time.Hour, time.Minute, 10)
		failure := errors.New("no")
		fail := func(context.Context) (string, error) { return "", failure }

		if _, err := answers.Get(t.Context(), "key", fail); !errors.Is(err, failure) {
			t.Fatalf("got %v", err)
		}
		if _, err := answers.Get(t.Context(), "key", func(context.Context) (string, error) { return "good", nil }); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Hour)
		if value, err := answers.Get(t.Context(), "key", fail); value != "good" || err != nil {
			t.Errorf("got %q, %v", value, err)
		}
		time.Sleep(48 * time.Hour)
		if _, err := answers.Get(t.Context(), "key", fail); !errors.Is(err, failure) {
			t.Errorf("a very old answer was used: %v", err)
		}
	})
}

func TestTheSameQuestionIsAskedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		answers := New[int](time.Hour, time.Minute, 10)
		var asked atomic.Int32
		ask := func(context.Context) (int, error) {
			time.Sleep(time.Second)
			return int(asked.Add(1)), nil
		}

		// The first one leaves early. That must not stop the question for the others.
		leaving, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()
		var waiting sync.WaitGroup
		waiting.Go(func() {
			if _, err := answers.Get(leaving, "key", ask); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("got %v", err)
			}
		})
		for range 5 {
			waiting.Go(func() {
				if value, err := answers.Get(t.Context(), "key", ask); value != 1 || err != nil {
					t.Errorf("got %d, %v", value, err)
				}
			})
		}
		waiting.Wait()
	})
}

func TestTheOldestAnswersMakeRoom(t *testing.T) {
	answers := New[int](time.Hour, time.Minute, 3)
	for number := range 10 {
		_, _ = answers.Get(t.Context(), strconv.Itoa(number), func(context.Context) (int, error) { return number, nil })
	}
	if len(answers.entries) != 3 {
		t.Errorf("%d answers are kept", len(answers.entries))
	}
}
