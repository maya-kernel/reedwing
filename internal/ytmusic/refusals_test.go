package ytmusic

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

var errUnreachable = errors.New("no connection")

func TestEachRefusalInARowDoublesTheRest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var refusals refusals
		refuse(t, &refusals, false)

		for _, rest := range []time.Duration{10 * time.Minute, 20 * time.Minute, 40 * time.Minute, 40 * time.Minute} {
			time.Sleep(rest - time.Second)
			if _, err := refusals.begin(t.Context()); !errors.Is(err, ErrRefused) {
				t.Fatalf("a question got through before %v were over: %v", rest, err)
			}
			time.Sleep(time.Second)
			refuse(t, &refusals, true)
		}

		time.Sleep(longestRest)
		finish(t, &refusals, true, nil)
		refuse(t, &refusals, false)
		time.Sleep(firstRest)
		finish(t, &refusals, true, ErrNotFound)
		finish(t, &refusals, false, nil)
	})
}

func TestQuestionsRefusedTogetherCountOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var refusals refusals
		for range 3 {
			if _, err := refusals.begin(t.Context()); err != nil {
				t.Fatal(err)
			}
		}

		refusals.end(false, ErrRefused)
		refusals.end(false, ErrRefused)
		// A late answer to a question from before says nothing about now.
		refusals.end(false, nil)
		if _, err := refusals.begin(t.Context()); !errors.Is(err, ErrRefused) {
			t.Errorf("a question got through: %v", err)
		}

		time.Sleep(firstRest)
		finish(t, &refusals, true, nil)
	})
}

func TestOneQuestionTriesWhileTheOthersWait(t *testing.T) {
	tests := map[string]struct {
		result   error
		expected error
	}{
		"answered": {result: nil, expected: nil},
		"refused":  {result: ErrRefused, expected: ErrRefused},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var refusals refusals
				refuse(t, &refusals, false)
				time.Sleep(firstRest)
				if isTrial, err := refusals.begin(t.Context()); !isTrial || err != nil {
					t.Fatalf("the first question doesn't try: %v", err)
				}

				var waiting sync.WaitGroup
				var mutex sync.Mutex
				results := []error{}
				for range 5 {
					waiting.Go(func() {
						isTrial, err := refusals.begin(t.Context())
						if isTrial {
							t.Error("a second question tries")
						}
						mutex.Lock()
						defer mutex.Unlock()
						results = append(results, err)
					})
				}
				synctest.Wait()
				if len(results) != 0 {
					t.Errorf("%d questions didn't wait", len(results))
				}

				refusals.end(true, test.result)
				waiting.Wait()
				for _, err := range results {
					if !errors.Is(err, test.expected) {
						t.Errorf("got %v", err)
					}
				}
			})
		})
	}
}

func TestATrialWithoutAnAnswerIsRepeated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var refusals refusals
		refuse(t, &refusals, false)
		time.Sleep(firstRest)
		if _, err := refusals.begin(t.Context()); err != nil {
			t.Fatal(err)
		}

		impatient, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := refusals.begin(impatient); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v", err)
		}

		refusals.end(true, errUnreachable)
		finish(t, &refusals, true, nil)
	})
}

func refuse(t *testing.T, refusals *refusals, isTrial bool) {
	t.Helper()
	finish(t, refusals, isTrial, ErrRefused)
}

// finish asks a question that has to get through, and ends it with the result.
func finish(t *testing.T, refusals *refusals, isTrial bool, result error) {
	t.Helper()
	isTrying, err := refusals.begin(t.Context())
	if err != nil {
		t.Fatalf("a question was kept back: %v", err)
	}
	if isTrying != isTrial {
		t.Fatalf("the question tries: %v", isTrying)
	}
	refusals.end(isTrying, result)
}
