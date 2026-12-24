package settingstore

import (
	"database/sql"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	s, err := Open(db, "app", func(k string) bool { return k != "redis_addr" })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSealedKeysRoundTripAndPlainKeysStayPlain(t *testing.T) {
	s := openTest(t)
	if err := s.Set("telegram_bot_token", "123:abc"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("redis_addr", "127.0.0.1:9736"); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key='telegram_bot_token'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "enc:v2:") || strings.Contains(raw, "123:abc") {
		t.Fatalf("token not sealed at rest: %q", raw)
	}
	if got, err := s.Get("telegram_bot_token"); err != nil || got != "123:abc" {
		t.Fatalf("token = %q, %v", got, err)
	}
	if got, err := s.Get("redis_addr"); err != nil || got != "127.0.0.1:9736" {
		t.Fatalf("addr = %q, %v", got, err)
	}
}

func TestPlaintextInSealedKeyIsAnError(t *testing.T) {
	s := openTest(t)
	if _, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES('smtp_pass','plain')`); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get("smtp_pass"); err == nil || got != "" {
		t.Fatalf("plaintext in a sealed key must not be returned: %q, %v", got, err)
	}
}

func TestEmptyValueStaysEmpty(t *testing.T) {
	s := openTest(t)
	if err := s.Set("referral_key", ""); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get("referral_key"); err != nil || got != "" {
		t.Fatalf("got %q, %v", got, err)
	}
}
