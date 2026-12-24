package ucp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/CarlSinclair/csuit-libs/ap2"
)

const testBase = "https://shop.test"

type shop struct {
	m      *Merchant
	db     *sql.DB
	price  int
	placed int
	halt   *Halt
}

func newShop(t *testing.T) *shop {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		`CREATE TABLE ucp_checkout_sessions (id TEXT PRIMARY KEY, status TEXT, currency TEXT, buyer_json TEXT, line_items_json TEXT, totals_json TEXT,
			ap2_negotiated BOOLEAN, customer_user_id INTEGER, order_id TEXT, note TEXT, checkout_mandate TEXT, payment_mandate TEXT,
			idempotency_key TEXT, request_id TEXT, created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME)`,
		`CREATE TABLE ucp_seen_nonces (nonce TEXT PRIMARY KEY, created_at DATETIME DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE ucp_mandate_events (order_id TEXT, session_id TEXT, kind TEXT, value TEXT, detail TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	keys := map[string]string{}
	ap2.SetStore(func(k string) (string, error) { return keys[k], nil }, func(k, v string) error { keys[k] = v; return nil })
	s := &shop{db: db, price: 500}
	quote := func(qty int) *Quote {
		return &Quote{Currency: "USD", Extra: map[string]any{"note": "kept"},
			LineItems: []map[string]any{{"id": "li_1", "item": map[string]any{"id": "A", "price": s.price}, "quantity": qty}},
			Totals:    Totals(s.price*qty, 0, -1)}
	}
	s.m = &Merchant{
		Store:         &Store{DB: db, OrderColumn: "order_id", Extra: []string{"note"}, EventTable: "ucp_mandate_events", EventOrder: "order_id", EventSession: "session_id"},
		BaseURL:       func(*http.Request) string { return testBase },
		TermsPath:     "/tos",
		RequireReady:  true,
		AllowUnpinned: func() bool { return true },
		Price: func(_ *http.Request, _ *Session, in *Request) (*Quote, error) {
			if len(in.LineItems) == 0 {
				return &Quote{Currency: "USD", Messages: []Message{Recoverable("missing", "$.line_items", "nothing to buy")}}, nil
			}
			return quote(in.LineItems[0].Quantity), nil
		},
		Requote: func(_ *http.Request, cur *Session) (*Quote, error) {
			return quote(Int(cur.LineItems[0]["quantity"])), nil
		},
		Place: func(*http.Request, *Session, *Mandate) (*Placed, *Halt) {
			if s.halt != nil {
				return nil, s.halt
			}
			s.placed++
			return &Placed{Ref: "order-1", Customer: 7}, nil
		},
	}
	return s
}

func (s *shop) call(t *testing.T, method, path, body string, hdr ...string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	s.m.ServeHTTP(w, r)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %v: %s", method, path, err, w.Body)
	}
	return w.Code, out
}

func (s *shop) open(t *testing.T, extra string) map[string]any {
	t.Helper()
	code, out := s.call(t, "POST", Path, `{"line_items":[{"item":{"id":"A"},"quantity":2}],"buyer":{"email":"a@b.c"}`+extra+`}`)
	if code != 201 || out["status"] != StatusReady {
		t.Fatalf("create = %d %v", code, out)
	}
	return out
}

func codeOf(out map[string]any) string {
	msgs, _ := out["messages"].([]any)
	if len(msgs) == 0 {
		return ""
	}
	m, _ := msgs[len(msgs)-1].(map[string]any)
	c, _ := m["code"].(string)
	return c
}

func b64(v any) string {
	raw, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func jwt(t *testing.T, k *ecdsa.PrivateKey, header, claims map[string]any) string {
	t.Helper()
	in := b64(header) + "." + b64(claims)
	sum := sha256.Sum256([]byte(in))
	r, s, err := ecdsa.Sign(rand.Reader, k, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func jwk(k *ecdsa.PrivateKey) map[string]any {
	enc := func(n *big.Int) string { return base64.RawURLEncoding.EncodeToString(n.FillBytes(make([]byte, 32))) }
	return map[string]any{"kty": "EC", "crv": "P-256", "x": enc(k.X), "y": enc(k.Y)}
}

func mandate(t *testing.T, checkout map[string]any, nonce string) string {
	t.Helper()
	issuer, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	holder, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	now := time.Now()
	tok := jwt(t, issuer, map[string]any{"alg": "ES256", "jwk": jwk(issuer)},
		map[string]any{"checkout": checkout, "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "cnf": map[string]any{"jwk": jwk(holder)}}) + "~"
	sum := sha256.Sum256([]byte(tok))
	return tok + jwt(t, holder, map[string]any{"alg": "ES256", "typ": "kb+jwt"},
		map[string]any{"aud": testBase, "iat": now.Unix(), "nonce": nonce, "sd_hash": base64.RawURLEncoding.EncodeToString(sum[:])})
}

func body(m string) string {
	raw, _ := json.Marshal(map[string]any{"ap2": map[string]any{"checkout_mandate": m}})
	return string(raw)
}

func TestTotals(t *testing.T) {
	for _, c := range []struct{ sub, disc, fee, lines, total int }{
		{10000, 0, -1, 2, 10000}, {10000, 1500, -1, 3, 8500}, {10000, 1500, 700, 4, 9200}, {10000, 0, 0, 3, 10000},
	} {
		got := Totals(c.sub, c.disc, c.fee)
		if len(got) != c.lines || Amount(got, "total") != c.total || Amount(got, "discount") != c.disc {
			t.Fatalf("%+v: %v", c, got)
		}
	}
}

func TestPlainPurchase(t *testing.T) {
	s := newShop(t)
	id := s.open(t, "")["id"].(string)
	for range 2 {
		code, out := s.call(t, "POST", Path+"/"+id+"/complete", "")
		if code != 200 || out["status"] != StatusCompleted {
			t.Fatalf("complete = %d %v", code, out)
		}
	}
	if s.placed != 1 {
		t.Fatalf("placed %d orders", s.placed)
	}
	if code, out := s.call(t, "POST", Path+"/"+id+"/cancel", ""); code != 409 {
		t.Fatalf("cancel of a completed session = %d %v", code, out)
	}
	if code, _ := s.call(t, "PUT", Path+"/"+id, `{}`); code != 409 {
		t.Fatalf("update of a completed session = %d", code)
	}
	got, err := s.m.Store.Load(id)
	if err != nil || got.OrderRef != "order-1" || got.Customer != 7 || got.Extra["note"] != "kept" {
		t.Fatalf("stored %+v %v", got, err)
	}
}

func TestIncompleteAndUnknown(t *testing.T) {
	s := newShop(t)
	code, out := s.call(t, "POST", Path, `{"buyer":{"email":"a@b.c"}}`)
	if code != 201 || out["status"] != StatusIncomplete || codeOf(out) != "missing" {
		t.Fatalf("create = %d %v", code, out)
	}
	id := out["id"].(string)
	if code, out := s.call(t, "POST", Path+"/"+id+"/complete", ""); code != 400 || codeOf(out) != "incomplete" {
		t.Fatalf("complete = %d %v", code, out)
	}
	code, out = s.call(t, "PUT", Path+"/"+id, `{"line_items":[{"item":{"id":"A"},"quantity":1}]}`)
	if code != 200 || out["status"] != StatusReady {
		t.Fatalf("the buyer should be kept on update: %d %v", code, out)
	}
	if code, _ := s.call(t, "GET", Path+"/chk_none", ""); code != 404 {
		t.Fatalf("unknown = %d", code)
	}
}

func TestIdempotencyKey(t *testing.T) {
	s := newShop(t)
	req := `{"line_items":[{"item":{"id":"A"},"quantity":1}],"buyer":{"email":"a@b.c"}}`
	_, a := s.call(t, "POST", Path, req, "Idempotency-Key", "k")
	code, b := s.call(t, "POST", Path, req, "Idempotency-Key", "k")
	if code != 200 || a["id"] != b["id"] {
		t.Fatalf("repeat = %d %v %v", code, a["id"], b["id"])
	}
	if code, out := s.call(t, "POST", Path, `{"buyer":{"email":"x@y.z"}}`, "Idempotency-Key", "k"); code != 409 || codeOf(out) != "idempotency_conflict" {
		t.Fatalf("somebody else's key = %d %v", code, out)
	}
}

func TestMandate(t *testing.T) {
	s := newShop(t)
	open := func() (map[string]any, string) {
		c := s.open(t, `,"ap2":{"negotiate":true}`)
		return c, Path + "/" + c["id"].(string) + "/complete"
	}
	c, path := open()
	if code, out := s.call(t, "POST", path, ""); code != 400 || codeOf(out) != "mandate_required" {
		t.Fatalf("no mandate = %d %v", code, out)
	}
	good := mandate(t, c, "n1")
	if code, out := s.call(t, "POST", path, body(good)); code != 200 || out["status"] != StatusCompleted {
		t.Fatalf("mandate = %d %v", code, out)
	}
	_, other := open()
	if code, _ := s.call(t, "POST", other, body(good)); code != 403 {
		t.Fatalf("replay on another session = %d", code)
	}
	cheap, path := open()
	cheap["totals"] = Totals(1, 0, -1)
	if code, out := s.call(t, "POST", path, body(mandate(t, cheap, "n2"))); code != 403 || codeOf(out) != "mandate_scope_mismatch" {
		t.Fatalf("changed total = %d %v", code, out)
	}
	bare, path := open()
	delete(bare, "ap2")
	if code, out := s.call(t, "POST", path, body(mandate(t, bare, "n3"))); code != 401 || codeOf(out) != "merchant_authorization_invalid" {
		t.Fatalf("unsigned checkout = %d %v", code, out)
	}
	if s.placed != 1 {
		t.Fatalf("placed %d orders", s.placed)
	}
	var kinds int
	if err := s.db.QueryRow(`SELECT COUNT(DISTINCT kind) FROM ucp_mandate_events WHERE order_id = 'order-1'`).Scan(&kinds); err != nil || kinds != 2 {
		t.Fatalf("evidence kinds = %d %v", kinds, err)
	}
	if err := s.m.Store.rememberNonce("n1"); err == nil {
		t.Fatal("a nonce was claimed twice")
	}
}

func TestPriceChangeStopsCompletion(t *testing.T) {
	s := newShop(t)
	id := s.open(t, "")["id"].(string)
	s.price = 600
	code, out := s.call(t, "POST", Path+"/"+id+"/complete", "")
	if code != 409 || codeOf(out) != "total_changed" || s.placed != 0 {
		t.Fatalf("complete = %d %v", code, out)
	}
	if code, out := s.call(t, "POST", Path+"/"+id+"/complete", ""); code != 200 {
		t.Fatalf("second complete = %d %v", code, out)
	}
}

func TestHandOffReleasesSession(t *testing.T) {
	s := newShop(t)
	id := s.open(t, "")["id"].(string)
	s.halt = HandOff("https://pay.test/x", "pay here")
	code, out := s.call(t, "POST", Path+"/"+id+"/complete", "")
	if code != 200 || out["continue_url"] != "https://pay.test/x" || out["status"] != StatusReady {
		t.Fatalf("hand off = %d %v", code, out)
	}
	s.halt = nil
	s.m.Sync = func(*Session) (string, error) { return "order-9", nil }
	if _, out := s.call(t, "GET", Path+"/"+id, ""); out["status"] != StatusCompleted {
		t.Fatalf("paid elsewhere = %v", out)
	}
}

func TestProfileURL(t *testing.T) {
	for in, want := range map[string]string{
		`profile="https://a.test/p"`: "https://a.test/p", `x=1; profile="https://a.test/p"`: "https://a.test/p", "https://a.test/p": "https://a.test/p", "http://a.test": "", "": "",
	} {
		if got := profileURL(in); got != want {
			t.Errorf("%q = %q", in, got)
		}
	}
}
