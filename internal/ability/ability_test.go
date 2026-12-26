package ability

import (
	"slices"
	"testing"
)

func TestExceptionsWinOverTheGeneralSwitches(t *testing.T) {
	granted := Granted([]Ability{Search, Radio}, Exceptions{Radio: true, Home: false})
	for ability, want := range map[Ability]bool{Search: false, Radio: true, Home: false, Pages: true} {
		if slices.Contains(granted, ability) != want {
			t.Errorf("%s: want %t in %v", ability, want, granted)
		}
	}
}

func TestUnknownAbilitiesAreRefused(t *testing.T) {
	if Check([]Ability{Search, "teleport"}) == nil || (Exceptions{"teleport": true}).Check() == nil {
		t.Error("an ability that doesn't exist was accepted")
	}
	if Check(All()) != nil {
		t.Error("an ability that exists was refused")
	}
}
