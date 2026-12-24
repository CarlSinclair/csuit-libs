package entry

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/twofa"
	"golang.org/x/crypto/bcrypt"

	_ "modernc.org/sqlite"
)

func TestHost(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT, password_hash TEXT, magic_token TEXT, magic_expires DATETIME, confirmed INTEGER DEFAULT 0, updated_at DATETIME)`); err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("right"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, email, password_hash) VALUES (1, 'a@x.test', ?), (2, 'off@x.test', ?)`, string(hash), string(hash)); err != nil {
		t.Fatal(err)
	}

	var token string
	sent := 0
	send := func(_ *http.Request, id int64) (err error) {
		sent++
		token, err = NewLink(db, id)
		return err
	}
	redirect := func(w http.ResponseWriter, r *http.Request, to, key string) { http.Redirect(w, r, to+"?m="+key, 303) }
	h := &Host[int64]{
		SignIn: &twofa.SignIn[int64]{
			ID:      func(id int64) int64 { return id },
			Load:    func(id int64) (int64, error) { return id, nil },
			Methods: func(*http.Request, int64) (twofa.Prefs, []twofa.Method) { return twofa.Prefs{}, nil },
			PasswordHash: func(id int64) (s string) {
				if err := db.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, id).Scan(&s); err != nil {
					t.Error(err)
				}
				return s
			},
			CheckPassword: func(pw, hash string) bool { return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil },
			Issue:         func(http.ResponseWriter, *http.Request, int64) (string, string) { return "/home", "" },
			Paths:         func(*http.Request) (string, string) { return "/step", "/login" },
			Fail:          redirect,
		},
		DB:      func() *sql.DB { return db },
		Captcha: func(id string) bool { return id == "ok" },
		Find: func(email string) (id int64, ok bool, err error) {
			err = db.QueryRow(`SELECT id FROM users WHERE email = ?`, email).Scan(&id)
			if err == sql.ErrNoRows {
				return 0, false, nil
			}
			return id, err == nil, err
		},
		Disabled:  func(id int64) bool { return id == 2 },
		SendLink:  send,
		SendReset: send,
		TakeLink:  func(tok string) (int64, bool, error) { return TakeLink(db, tok) },
		Notice:    redirect,
	}
	post := func(f http.HandlerFunc, email, pw, action, captcha string) string {
		form := url.Values{"email": {email}, "password": {pw}, "action": {action}, "captcha_id": {captcha}}
		r := httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		f(w, r)
		return w.Header().Get("Location")
	}
	open := func(tok string) string {
		w := httptest.NewRecorder()
		h.Verify(w, httptest.NewRequest("GET", "/auth/verify?token="+url.QueryEscape(tok), nil))
		return w.Header().Get("Location")
	}

	for _, c := range []struct{ name, email, pw, action, captcha, want string }{
		{"no email", "", "right", "password", "ok", "/login?m=missing_email"},
		{"no captcha", "a@x.test", "right", "password", "", "/login?m=captcha_required"},
		{"no action", "a@x.test", "right", "", "ok", "/login?m=invalid_request"},
		{"wrong password", "a@x.test", "wrong", "password", "ok", "/login?m=invalid_credentials"},
		{"unknown", "b@x.test", "right", "password", "ok", "/login?m=invalid_credentials"},
		{"disabled", "off@x.test", "right", "password", "ok", "/login?m=account_disabled"},
		{"password", " A@x.test ", "right", "password", "ok", "/home"},
		{"link to unknown", "b@x.test", "", "magic", "ok", "/login?m=check_email"},
		{"link to disabled", "off@x.test", "", "magic", "ok", "/login?m=check_email"},
	} {
		if got := post(h.Submit, c.email, c.pw, c.action, c.captcha); got != c.want {
			t.Errorf("%s -> %s, want %s", c.name, got, c.want)
		}
	}
	r := httptest.NewRequest("POST", "/reauth", nil)
	if id, key, err := h.Reauth(r, "A@x.test", "right"); id != 1 || key != "" || err != nil {
		t.Errorf("reauth -> %d %q %v", id, key, err)
	}
	if id, key, err := h.Reauth(r, "off@x.test", "right"); id != 0 || key != "account_disabled" || err != nil {
		t.Errorf("reauth disabled -> %d %q %v", id, key, err)
	}
	if sent != 0 {
		t.Fatalf("%d links sent to people who must not get one", sent)
	}

	if got := post(h.Submit, "a@x.test", "", "magic", "ok"); got != "/login?m=check_email" || sent != 1 {
		t.Fatalf("magic link -> %s, sent %d", got, sent)
	}
	if got := open("wrong"); got != "/login?m=invalid_token" {
		t.Fatalf("wrong token -> %s", got)
	}
	if got := open(""); got != "/login?m=invalid_token" {
		t.Fatalf("empty token -> %s", got)
	}
	if got := open(token); got != "/home" {
		t.Fatalf("link -> %s", got)
	}
	if got := open(token); got != "/login?m=invalid_token" {
		t.Fatalf("link opened twice -> %s", got)
	}

	if got := post(h.Forgot, "a@x.test", "", "", "ok"); got != ForgotPath+"?m=check_email" || sent != 2 {
		t.Fatalf("reset -> %s, sent %d", got, sent)
	}
	if _, err := db.Exec(`UPDATE users SET magic_expires = '2020-01-01 00:00:00'`); err != nil {
		t.Fatal(err)
	}
	if got := open(token); got != "/login?m=invalid_token" {
		t.Fatalf("expired link -> %s", got)
	}
}
