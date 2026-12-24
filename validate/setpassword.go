package validate

import (
	"database/sql"
	"errors"
	"fmt"
)

// The refusals of SetPassword; anything else it returns is a fault.
var (
	ErrPasswordMismatch = errors.New("password and confirmation differ")
	ErrPasswordWeak     = errors.New("password does not meet the policy")
)

// SetPassword checks a new password against its confirmation and the shared
// policy and stores it for the user. The caller has confirmed who is asking and
// ends the user's other sessions afterwards.
func SetPassword(db *sql.DB, userID int64, password, confirm string) error {
	if !PasswordsMatch(password, confirm) {
		return ErrPasswordMismatch
	}
	if err := CheckPassword(password); err != nil {
		return ErrPasswordWeak
	}
	hash, err := HashPassword(password)
	if err != nil {
		return fmt.Errorf("hashing the new password of user %d: %w", userID, err)
	}
	if _, err := db.Exec("UPDATE users SET password_hash = ? WHERE id = ?", hash, userID); err != nil {
		return fmt.Errorf("storing the new password of user %d: %w", userID, err)
	}
	return nil
}
