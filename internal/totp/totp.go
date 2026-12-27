// Package totp checks the codes of authenticator apps, as RFC 6238 describes them.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Authenticator apps ignore other values, or don't support them.
const (
	secretBytes = 20
	stepSeconds = 30
	codeRange   = 1_000_000

	// allowedDrift accepts the code before and after the current one: clocks differ, and typing
	// takes a while.
	allowedDrift = 1
)

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns what an authenticator app needs to make codes.
func NewSecret() string {
	secret := make([]byte, secretBytes)
	rand.Read(secret) // never fails
	return encoding.EncodeToString(secret)
}

// SetupAddress is what the app reads from a QR code.
func SetupAddress(name, secret string) string {
	values := url.Values{"secret": {secret}, "issuer": {name}}
	return "otpauth://totp/" + url.PathEscape(name) + "?" + values.Encode()
}

// Step finds the period of time a code belongs to, around now. Remember it to refuse the same
// code a second time.
func Step(secret, code string, now time.Time) (step int64, isRight bool) {
	key, err := encoding.DecodeString(secret)
	if err != nil || len(key) != secretBytes {
		return 0, false
	}

	given := []byte(strings.ReplaceAll(code, " ", ""))
	current := now.Unix() / stepSeconds
	for candidate := current - allowedDrift; candidate <= current+allowedDrift; candidate++ {
		if subtle.ConstantTimeCompare(given, []byte(codeAt(key, candidate))) == 1 {
			step, isRight = candidate, true
		}
	}
	return step, isRight
}

// Code returns the code of a moment.
func Code(secret string, moment time.Time) (string, error) {
	key, err := encoding.DecodeString(secret)
	if err != nil {
		return "", err
	}
	return codeAt(key, moment.Unix()/stepSeconds), nil
}

func codeAt(key []byte, step int64) string {
	signer := hmac.New(sha1.New, key)
	binary.Write(signer, binary.BigEndian, step)
	hash := signer.Sum(nil)

	// The last four bits say which four bytes make the code.
	start := hash[len(hash)-1] & 0x0f
	number := binary.BigEndian.Uint32(hash[start:]) & 0x7fffffff
	return fmt.Sprintf("%06d", number%codeRange)
}
