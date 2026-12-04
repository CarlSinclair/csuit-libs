package secretbox

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const SettingsKeyRow = "_settings_key"

func LoadSettingsKeyring(db *sql.DB) (*Keyring, error) {
	var raw string
	err := db.QueryRow(`SELECT value FROM settings WHERE key=?`, SettingsKeyRow).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("settings key row %q is missing from the settings table; add it manually", SettingsKeyRow)
	}
	if err != nil {
		return nil, fmt.Errorf("read settings key from database: %w", err)
	}
	key, err := ParseKey(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("settings key in database: %w", err)
	}
	return New("k1", map[string][]byte{"k1": key})
}
