package admin

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/maya-kernel/reedwing/internal/jsonfile"
	"github.com/maya-kernel/reedwing/internal/totp"
)

const (
	maxUserNameLength = 40
	minPasswordLength = 8
	saltBytes         = 16
	// Makes each guess slow for someone who has the file.
	hashRounds = 600_000
)

var (
	errAccountExists = errors.New("there is an account already")
	errUserName      = errors.New("the user name must have 1 to 40 characters")
	errPassword      = errors.New("the password must have at least 8 characters")
)

// Account is the user name and password of the person who runs Reedwing. Its file
// only holds a hash of the password. It is safe for concurrent use.
type Account struct {
	path  string
	mutex sync.Mutex
	saved savedAccount
	// lastCodeStep belongs to the last code that was used. No code works twice.
	lastCodeStep int64
}

type savedAccount struct {
	UserName     string `json:"userName"`
	Salt         []byte `json:"salt"`
	PasswordHash []byte `json:"passwordHash"`
	// Outside is missing while the page only opens at home.
	Outside *outsideSignIn `json:"outside,omitempty"`
}

// outsideSignIn is what signing in from outside needs besides the password.
type outsideSignIn struct {
	// Address is the only one the page opens at. Another one has to be switched on again.
	Address    string `json:"address"`
	CodeSecret string `json:"codeSecret"`
}

// OpenAccount reads the file, which is missing until the account is created.
func OpenAccount(path string) (*Account, error) {
	account := &Account{path: path}
	return account, jsonfile.Read(path, &account.saved)
}

func (account *Account) exists() bool {
	account.mutex.Lock()
	defer account.mutex.Unlock()
	return account.saved.UserName != ""
}

// create works once: the first person to open the page gets the account.
func (account *Account) create(userName, password string) error {
	userName = strings.TrimSpace(userName)
	nameLength := utf8.RuneCountInString(userName)
	if nameLength < 1 || nameLength > maxUserNameLength || strings.ContainsFunc(userName, unicode.IsControl) {
		return errUserName
	}
	if utf8.RuneCountInString(password) < minPasswordLength {
		return errPassword
	}

	account.mutex.Lock()
	defer account.mutex.Unlock()
	if account.saved.UserName != "" {
		return errAccountExists
	}

	salt := make([]byte, saltBytes)
	rand.Read(salt) // never fails
	hash, err := hashPassword(password, salt)
	if err != nil {
		return err
	}
	created := savedAccount{UserName: userName, Salt: salt, PasswordHash: hash}
	if err := jsonfile.Write(account.path, created); err != nil {
		return err
	}
	account.saved = created
	return nil
}

// isRight takes equally long for a wrong user name and a wrong password.
func (account *Account) isRight(userName, password string) bool {
	account.mutex.Lock()
	defer account.mutex.Unlock()
	return account.isRightPassword(userName, password)
}

// isRightFromOutside looks at the code first. Checking a password is slow on purpose, and
// strangers without a code must not keep Reedwing busy with it.
func (account *Account) isRightFromOutside(given credentials) bool {
	account.mutex.Lock()
	defer account.mutex.Unlock()

	if account.saved.Outside == nil {
		return false
	}
	step, isRight := totp.Step(account.saved.Outside.CodeSecret, given.Code, time.Now())
	if !isRight || step <= account.lastCodeStep || !account.isRightPassword(given.UserName, given.Password) {
		return false
	}
	account.lastCodeStep = step
	return true
}

// outsideAddress is where the page opens from outside, or empty.
func (account *Account) outsideAddress() string {
	account.mutex.Lock()
	defer account.mutex.Unlock()
	if account.saved.Outside == nil {
		return ""
	}
	return account.saved.Outside.Address
}

// setOutside opens the page at an address, or nowhere outside with nil.
func (account *Account) setOutside(wanted *outsideSignIn) error {
	account.mutex.Lock()
	defer account.mutex.Unlock()

	next := account.saved
	next.Outside = wanted
	if err := jsonfile.Write(account.path, next); err != nil {
		return err
	}
	account.saved = next
	return nil
}

// isRightPassword needs the mutex held.
func (account *Account) isRightPassword(userName, password string) bool {
	hash, err := hashPassword(password, account.saved.Salt)
	isRight := err == nil && subtle.ConstantTimeCompare(hash, account.saved.PasswordHash) == 1
	return isRight && strings.EqualFold(strings.TrimSpace(userName), account.saved.UserName)
}

func hashPassword(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, hashRounds, sha256.Size)
}
