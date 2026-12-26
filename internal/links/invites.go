package links

import (
	"crypto/rand"
	"crypto/subtle"
	"slices"
	"strings"
	"time"
)

const (
	maxInvites     = 50
	inviteLifetime = 7 * 24 * time.Hour

	// No 0, 1, I or O, which are easy to mix up. 32 letters use 5 bits each.
	codeLetters   = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	codeLength    = 8
	codeGroupSize = 4
)

// Invite makes one link. Its code is kept readable, because the host has to be able
// to pass it on.
type Invite struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Invites returns the invites that still work, the oldest first.
func (store *Store) Invites() []Invite {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return withoutExpired(store.saved.Invites)
}

// NewInvite makes an invite for one link.
func (store *Store) NewInvite() (Invite, error) {
	invite := Invite{Code: newCode(), ExpiresAt: time.Now().UTC().Add(inviteLifetime)}
	err := store.change(func(edited *contents) error {
		if len(edited.Invites) >= maxInvites {
			return ErrFull
		}
		edited.Invites = append(edited.Invites, invite)
		return nil
	})
	return invite, err
}

// RemoveInvite makes a code useless.
func (store *Store) RemoveInvite(code string) error {
	return store.change(func(edited *contents) error {
		position := findInvite(edited.Invites, code)
		if position < 0 {
			return ErrNotFound
		}
		edited.Invites = slices.Delete(edited.Invites, position, position+1)
		return nil
	})
}

// findInvite forgives small letters, spaces and missing dashes.
func findInvite(invites []Invite, code string) int {
	typed := []byte(plainCode(code))
	return slices.IndexFunc(invites, func(invite Invite) bool {
		return subtle.ConstantTimeCompare(typed, []byte(plainCode(invite.Code))) == 1
	})
}

func plainCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
}

func newCode() string {
	random := make([]byte, codeLength)
	rand.Read(random) // never fails

	var code strings.Builder
	for position, value := range random {
		if position == codeGroupSize {
			code.WriteByte('-')
		}
		code.WriteByte(codeLetters[int(value)%len(codeLetters)])
	}
	return code.String()
}

func withoutExpired(invites []Invite) []Invite {
	now := time.Now()
	valid := []Invite{}
	for _, invite := range invites {
		if invite.ExpiresAt.After(now) {
			valid = append(valid, invite)
		}
	}
	return valid
}
