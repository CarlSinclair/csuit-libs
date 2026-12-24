// Package validate holds the input checks and password hashing shared by the
// apps: email and username format, password strength rules, and a
// bcrypt wrapper that limits how many hashes run at once.
package validate

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/CarlSinclair/csuit-libs/logger"
	"golang.org/x/crypto/bcrypt"
)

// BcryptCost is the work factor for new hashes. Tests may lower it.
var BcryptCost = 12

var (
	emailRegex    = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,6}$`)
	usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	bcryptSlots   = make(chan struct{}, 2)
)

func IsValidEmail(email string) bool { return emailRegex.MatchString(email) }

// IsValidUsername allows letters, numbers, underscores and hyphens.
func IsValidUsername(username string) bool { return usernameRegex.MatchString(username) }

func acquireBcryptSlot() func() {
	start := time.Now()
	bcryptSlots <- struct{}{}
	if waited := time.Since(start); waited > 5*time.Second {
		logger.Warn("password hashing queue: a login waited %s for a free slot", waited.Round(time.Millisecond))
	}
	return func() { <-bcryptSlots }
}

// HashPassword returns a bcrypt hash. At most two hashes run at once; further
// callers queue instead of starving the machine.
func HashPassword(password string) (string, error) {
	release := acquireBcryptSlot()
	defer release()
	b, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	return string(b), err
}

// CheckPasswordHash compares a plain password with a bcrypt hash, queued the
// same way as HashPassword.
func CheckPasswordHash(password, hash string) bool {
	release := acquireBcryptSlot()
	defer release()
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

var (
	dummyOnce sync.Once
	dummyHash string
)

// BurnPasswordCheck spends the same time as a real password check. Call it
// when the account does not exist so login timing does not reveal which
// emails are registered.
func BurnPasswordCheck(password string) {
	dummyOnce.Do(func() {
		h, err := HashPassword("dummy-password-for-timing")
		if err != nil {
			logger.Error("validate: could not build the dummy password hash: %v", err)
			return
		}
		dummyHash = h
	})
	if dummyHash != "" {
		CheckPasswordHash(password, dummyHash)
	}
}

func PasswordsMatch(p1, p2 string) bool { return p1 == p2 }

// PasswordStrengthErrors returns the i18n keys of the unmet requirements.
const (
	MinPasswordLen = 8
	MaxPasswordLen = 72
)

// CheckPassword is the one password policy for every product.
func CheckPassword(password string) error {
	if len(password) > MaxPasswordLen {
		return errors.New("password_too_long")
	}
	if errs := PasswordStrengthErrors(password); len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func PasswordStrengthErrors(password string) []string {
	var errs []string
	if len(password) < MinPasswordLen {
		errs = append(errs, "password_strength_min_chars")
	}
	var upper, lower, digit, special bool
	for _, c := range password {
		switch {
		case unicode.IsUpper(c):
			upper = true
		case unicode.IsLower(c):
			lower = true
		case unicode.IsDigit(c):
			digit = true
		case IsSpecialChar(c):
			special = true
		}
	}
	if !upper {
		errs = append(errs, "password_strength_uppercase")
	}
	if !lower {
		errs = append(errs, "password_strength_lowercase")
	}
	if !digit {
		errs = append(errs, "password_strength_digit")
	}
	if !special {
		errs = append(errs, "password_strength_special_char")
	}
	return errs
}

// GeneratePassword returns a random password that passes
// PasswordStrengthErrors; the fixed suffix supplies every character class.
func GeneratePassword() (string, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("password entropy: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b) + "-Aa1", nil
}

func IsSpecialChar(r rune) bool {
	return strings.ContainsRune("!@#$%^&*()-_+=[]{}|;:'\",.<>/?`~", r)
}
