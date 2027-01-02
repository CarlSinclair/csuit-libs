package passkeys

import (
	"bytes"
	"database/sql"
	"net/http/httptest"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	_ "modernc.org/sqlite"
)

func svc(t *testing.T) *Service {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT, webauthn_id BLOB)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, email) VALUES (7, 'a@x'), (8, 'b@x')`); err != nil {
		t.Fatal(err)
	}
	return &Service{DisplayName: "Test", DB: func() *sql.DB { return db }, Dialect: SQLite}
}

func TestHandleIsStoredStableAndDiffersBetweenUsers(t *testing.T) {
	s := svc(t)
	a, err := s.userHandle(7)
	if err != nil || len(a) != 32 {
		t.Fatalf("handle for user 7: %v len=%d", err, len(a))
	}
	again, err := s.userHandle(7)
	if err != nil || !bytes.Equal(a, again) {
		t.Fatalf("the same user must always get the stored handle: %v", err)
	}
	other, err := s.userHandle(8)
	if err != nil || bytes.Equal(a, other) {
		t.Fatalf("two users must not share a handle: %v", err)
	}
}

func TestRelyingPartyFollowsTheRequestHost(t *testing.T) {
	s := svc(t)
	cases := map[string]string{"shop.example.com": "shop.example.com", "shop.example.com:8443": "shop.example.com"}
	for host, wantID := range cases {
		r := httptest.NewRequest("GET", "https://"+host+"/", nil)
		wa, err := s.rpFor(r)
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		if wa.Config.RPID != wantID {
			t.Errorf("%s: RPID = %q, want %q", host, wa.Config.RPID, wantID)
		}
		if len(wa.Config.RPOrigins) != 1 || wa.Config.RPOrigins[0] != "https://"+host {
			t.Errorf("%s: origins = %v", host, wa.Config.RPOrigins)
		}
	}
}

func TestSessionDeviceShowsStoredLabel(t *testing.T) {
	if got := (SessionInfo{UserAgent: "Chrome / Linux"}).Device(); got != "Chrome / Linux" {
		t.Errorf("got %q", got)
	}
}

func TestNewPasskeysPreferPostQuantumAndKeepOneCurve(t *testing.T) {
	curves := map[webauthncose.COSEAlgorithmIdentifier]bool{
		webauthncose.AlgES256: true, webauthncose.AlgES384: true, webauthncose.AlgES512: true,
		webauthncose.AlgES256K: true, webauthncose.AlgEdDSA: true,
	}
	algs := registrationAlgorithms()
	if algs[0].Algorithm != webauthncose.AlgMLDSA87 {
		t.Fatalf("ML-DSA-87 must be offered first, got %v", algs[0].Algorithm)
	}
	for i, a := range algs {
		if curves[a.Algorithm] && (a.Algorithm != webauthncose.AlgES256 || i != len(algs)-1) {
			t.Fatalf("only ES256 may remain, and last: %v at %d", a.Algorithm, i)
		}
	}
}
