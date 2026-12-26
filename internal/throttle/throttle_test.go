package throttle

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestThrottle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		throttle := New(2, time.Minute)
		throttle.Mistake()
		time.Sleep(30 * time.Second)
		if throttle.IsBlocked() {
			t.Fatal("blocked too early")
		}

		throttle.Mistake()
		if !throttle.IsBlocked() {
			t.Fatal("not blocked after too many mistakes")
		}
		time.Sleep(30 * time.Second)
		if throttle.IsBlocked() {
			t.Fatal("still blocked after the first mistake is old")
		}
	})
}
