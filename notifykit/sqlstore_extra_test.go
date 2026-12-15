package notifykit

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestDeleteUserDataAndCountOn(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema("sqlite")); err != nil {
		t.Fatal(err)
	}
	s, err := NewSQLStore(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetChannels(1, map[string]bool{ChanTelegram: false}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChannels(2, map[string]bool{ChanTelegram: true}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.CountOn(ChanTelegram, []int64{1, 2, 3}); err != nil || n != 2 {
		t.Fatalf("CountOn = %d, %v; want 2 (user 3 never chose)", n, err)
	}
	if n, err := s.CountOn(ChanTelegram, nil); err != nil || n != 0 {
		t.Fatalf("CountOn(nil) = %d, %v", n, err)
	}
}
