package secretbox

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func settingsDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSettingsKeyIsCreatedOnAFreshDatabaseAndKept(t *testing.T) {
	db := settingsDB(t)
	if _, err := LoadSettingsKeyring(db); err != nil {
		t.Fatalf("fresh database: %v", err)
	}
	var first string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key=?`, SettingsKeyRow).Scan(&first); err != nil || first == "" {
		t.Fatalf("key row not stored: %v", err)
	}
	if _, err := LoadSettingsKeyring(db); err != nil {
		t.Fatal(err)
	}
	var second string
	db.QueryRow(`SELECT value FROM settings WHERE key=?`, SettingsKeyRow).Scan(&second)
	if first != second {
		t.Fatal("second load replaced the key")
	}
}

func TestSettingsKeyIsNotCreatedOverSealedValues(t *testing.T) {
	db := settingsDB(t)
	if _, err := db.Exec(`INSERT INTO settings(key,value) VALUES('telegram.token','enc:v2:abcd:xyz')`); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSettingsKeyring(db); err == nil {
		t.Fatal("expected an error: a new key would orphan sealed values")
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM settings WHERE key=?`, SettingsKeyRow).Scan(&n)
	if n != 0 {
		t.Fatal("key row was created anyway")
	}
}
