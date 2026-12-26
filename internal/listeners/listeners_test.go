package listeners

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestOnlySoManyLinksListenAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		listeners := New(1)
		_, firstDone, isAllowed := listeners.Start(t.Context(), "laptop")
		if !isAllowed {
			t.Fatal("refused the first listener")
		}
		_, secondDone, isAllowed := listeners.Start(t.Context(), "laptop")
		if !isAllowed || listeners.Count() != 1 {
			t.Fatal("counted one listener's second song as another listener")
		}
		if _, _, isAllowed := listeners.Start(t.Context(), "phone"); isAllowed {
			t.Fatal("allowed one too many")
		}

		firstDone()
		secondDone()
		time.Sleep(listeningFor - time.Second)
		if _, _, isAllowed := listeners.Start(t.Context(), "phone"); isAllowed {
			t.Fatal("forgot a listener whose song may still be playing")
		}
		time.Sleep(time.Second)
		_, done, isAllowed := listeners.Start(t.Context(), "phone")
		if !isAllowed {
			t.Fatal("still counts a listener who left")
		}
		done()
	})
}

func TestStopCutsOffTheSong(t *testing.T) {
	listeners := New(5)
	laptop, laptopDone, _ := listeners.Start(t.Context(), "laptop")
	phone, phoneDone, _ := listeners.Start(t.Context(), "phone")
	defer phoneDone()

	listeners.Stop("laptop")
	if laptop.Err() == nil || phone.Err() != nil {
		t.Fatalf("laptop %v, phone %v", laptop.Err(), phone.Err())
	}
	laptopDone()
	if count := listeners.Count(); count != 1 {
		t.Fatalf("%d are listening", count)
	}
}
