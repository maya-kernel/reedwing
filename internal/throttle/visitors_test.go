package throttle

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

func TestEachVisitorHasTheirOwnTries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		visitors := NewVisitors(2, time.Minute)
		visitors.Try("one")
		time.Sleep(20 * time.Second)
		if wait := visitors.Try("one"); wait != 0 {
			t.Fatalf("the second try has to wait %s", wait)
		}
		if wait := visitors.Try("one"); wait != 40*time.Second {
			t.Fatalf("the third try has to wait %s", wait)
		}
		if wait := visitors.Try("two"); wait != 0 {
			t.Fatalf("somebody else has to wait %s", wait)
		}

		time.Sleep(40 * time.Second)
		if wait := visitors.Try("one"); wait != 0 {
			t.Fatalf("after the period, a try has to wait %s", wait)
		}
	})
}

func TestARightTryStartsOver(t *testing.T) {
	visitors := NewVisitors(1, time.Minute)
	visitors.Try("one")
	visitors.Forget("one")
	if wait := visitors.Try("one"); wait != 0 {
		t.Fatalf("has to wait %s", wait)
	}
}

func TestAFloodNeitherFillsTheMemoryNorLocksOut(t *testing.T) {
	visitors := NewVisitors(1, time.Hour)
	for number := range 2 * maxVisitors {
		visitors.Try(strconv.Itoa(number))
	}
	if count := len(visitors.tries); count > maxVisitors {
		t.Errorf("remembers %d visitors", count)
	}
	if wait := visitors.Try("the host"); wait != 0 {
		t.Errorf("the host has to wait %s", wait)
	}
}
