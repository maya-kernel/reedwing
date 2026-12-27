package totp

import (
	"testing"
	"time"
)

// The secret and codes come from RFC 6238, appendix B, cut to six digits.
const knownSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestCodesOfTheStandard(t *testing.T) {
	for seconds, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924",
		2000000000: "279037", 20000000000: "353130",
	} {
		if code, err := Code(knownSecret, time.Unix(seconds, 0)); err != nil || code != want {
			t.Errorf("at %d the code is %s, %v", seconds, code, err)
		}
	}
}

func TestStep(t *testing.T) {
	secret := NewSecret()
	now := time.Unix(1_800_000_000, 0)
	for name, test := range map[string]struct {
		made    time.Duration
		isRight bool
	}{
		"now": {0, true}, "just before": {-30 * time.Second, true}, "a clock ahead": {30 * time.Second, true},
		"too old": {-60 * time.Second, false}, "too early": {60 * time.Second, false},
	} {
		code, err := Code(secret, now.Add(test.made))
		if err != nil {
			t.Fatal(err)
		}
		step, isRight := Step(secret, code[:3]+" "+code[3:], now)
		if isRight != test.isRight || isRight && step != now.Add(test.made).Unix()/stepSeconds {
			t.Errorf("%s: step %d, right %t", name, step, isRight)
		}
	}
}

func TestNothingIsNoCode(t *testing.T) {
	for _, secret := range []string{"", "AAAA", "not base32!", NewSecret()} {
		for _, code := range []string{"", " ", "12345", "abcdef"} {
			if _, isRight := Step(secret, code, time.Now()); isRight {
				t.Errorf("the code %q is right for the secret %q", code, secret)
			}
		}
	}
}
