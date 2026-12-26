package admin

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/maya-kernel/reedwing/internal/jsonfile"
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
}

type savedAccount struct {
	UserName     string `json:"userName"`
	Salt         []byte `json:"salt"`
	PasswordHash []byte `json:"passwordHash"`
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

	hash, err := hashPassword(password, account.saved.Salt)
	isRightPassword := err == nil && subtle.ConstantTimeCompare(hash, account.saved.PasswordHash) == 1
	return isRightPassword && strings.EqualFold(strings.TrimSpace(userName), account.saved.UserName)
}

func hashPassword(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, hashRounds, sha256.Size)
}
