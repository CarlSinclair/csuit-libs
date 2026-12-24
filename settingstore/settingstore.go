// Package settingstore is the settings table of an app that has no controller:
// key and value rows in the app's own database. Secret rows are sealed with the
// settings key kept in the same database, the keyring the hub products use.
//
// The table is settings(key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT ”).
package settingstore

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/CarlSinclair/csuit-libs/secretbox"
)

type Store struct {
	db     *sql.DB
	kr     *secretbox.Keyring
	name   string
	secret func(key string) bool
}

// Open returns the settings of the app called name. Values of the keys secret
// reports are sealed at rest; name is part of their seal, so it never changes.
func Open(db *sql.DB, name string, secret func(key string) bool) (*Store, error) {
	kr, err := secretbox.LoadSettingsKeyring(db)
	if err != nil {
		return nil, fmt.Errorf("%s settings keyring: %w", name, err)
	}
	return &Store{db: db, kr: kr, name: name, secret: secret}, nil
}

func (s *Store) label(key string) string { return s.name + ":" + key }

func (s *Store) Get(key string) (string, error) {
	var v string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("read setting %s: %w", key, err)
	}
	v = strings.TrimSpace(v)
	if v == "" || !s.secret(key) {
		return v, nil
	}
	plain, err := s.kr.Open(s.label(key), v)
	if err != nil {
		return "", fmt.Errorf("open sealed setting %s, re-enter it: %w", key, err)
	}
	return plain, nil
}

func (s *Store) Set(key, value string) error {
	value = strings.TrimSpace(value)
	if value != "" && s.secret(key) {
		sealed, err := s.kr.Seal(s.label(key), value)
		if err != nil {
			return fmt.Errorf("seal setting %s: %w", key, err)
		}
		value = sealed
	}
	if _, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value); err != nil {
		return fmt.Errorf("save setting %s: %w", key, err)
	}
	return nil
}
