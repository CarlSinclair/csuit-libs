package entry

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/CarlSinclair/csuit-libs/authkit"
)

// NewLink stores a fresh one-time token in users.magic_token (hashed) and
// returns it for the emailed link. It replaces any earlier token.
func NewLink(db *sql.DB, userID int64) (string, error) {
	token, expires, err := authkit.GenerateMagicToken()
	if err != nil {
		return "", fmt.Errorf("one-time token for user %d: %w", userID, err)
	}
	if _, err := db.Exec("UPDATE users SET magic_token = ?, magic_expires = ? WHERE id = ?", authkit.HashToken(token), expires.UTC().Format(time.DateTime), userID); err != nil {
		return "", fmt.Errorf("storing the one-time token of user %d: %w", userID, err)
	}
	return token, nil
}

// FindLink returns whose unexpired token this is without spending it.
func FindLink(db *sql.DB, token string) (userID int64, ok bool, err error) {
	if token == "" {
		return 0, false, nil
	}
	err = db.QueryRow("SELECT id FROM users WHERE magic_token = ? AND magic_expires > ?", authkit.HashToken(token), time.Now().UTC().Format(time.DateTime)).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return userID, err == nil, err
}

// TakeLink spends a token and confirms the address it was sent to. Of two
// requests with the same token only one gets ok.
func TakeLink(db *sql.DB, token string) (userID int64, ok bool, err error) {
	userID, ok, err = FindLink(db, token)
	if err != nil || !ok {
		return 0, false, err
	}
	res, err := db.Exec("UPDATE users SET magic_token = NULL, magic_expires = NULL, confirmed = 1, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND magic_token = ?", userID, authkit.HashToken(token))
	if err != nil {
		return 0, false, fmt.Errorf("spending the one-time token of user %d: %w", userID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, false, fmt.Errorf("spending the one-time token of user %d: %w", userID, err)
	}
	return userID, n > 0, nil
}
