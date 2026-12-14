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
		raw, err = seedSettingsKey(db)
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

func seedSettingsKey(db *sql.DB) (string, error) {
	var sealed int
	if err := db.QueryRow(`SELECT COUNT(*) FROM settings WHERE value LIKE 'enc:%'`).Scan(&sealed); err != nil {
		return "", fmt.Errorf("check for sealed settings before creating the settings key: %w", err)
	}
	if sealed > 0 {
		return "", fmt.Errorf("settings key row %q is missing but %d sealed settings exist, so a new key would orphan them; restore the row from backup", SettingsKeyRow, sealed)
	}
	fresh, err := NewKey()
	if err != nil {
		return "", err
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)`, SettingsKeyRow, fresh); err != nil {
		return "", fmt.Errorf("create settings key row %q: %w", SettingsKeyRow, err)
	}
	var raw string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key=?`, SettingsKeyRow).Scan(&raw); err != nil {
		return "", fmt.Errorf("read back settings key row %q: %w", SettingsKeyRow, err)
	}
	return raw, nil
}
