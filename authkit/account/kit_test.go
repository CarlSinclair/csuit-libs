package account

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"errors"
	libredis "github.com/CarlSinclair/csuit-libs/redis"
	"github.com/CarlSinclair/csuit-libs/ssokit"
	"github.com/CarlSinclair/csuit-libs/twofa"
	"github.com/alicebob/miniredis/v2"
	"time"
)

func newKit(t *testing.T) *Kit {
	t.Helper()
	mr := miniredis.RunT(t)
	libredis.Configure(libredis.Options{DefaultPrefix: "t:", Settings: func() (libredis.Settings, error) { return libredis.Settings{Addr: mr.Addr()}, nil }})
	libredis.Init("")
	db, err := OpenOwn(nil, "acctest", fstest.MapFS{"migrations/001_baseline.sql": {Data: []byte("-- +goose Up\nCREATE TABLE IF NOT EXISTS probe(id INTEGER);\n")}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(id, email, created_at) VALUES(7, 'a@example.com', 'x')`); err != nil {
		t.Fatal(err)
	}
	k, err := New(Config{
		Name: "Test", Prefix: "test", DB: db, Home: "/home",
		Load: func(id int64) (Subject, bool, error) {
			s := Subject{ID: id}
			err := db.QueryRow(`SELECT email FROM users WHERE id=? AND active=1`, id).Scan(&s.Email)
			if errors.Is(err, sql.ErrNoRows) {
				return s, false, nil
			}
			return s, err == nil, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestSessionLifecycle(t *testing.T) {
	k := newKit(t)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/auth", nil)
	dest, err := k.SignIn(rr, req, Subject{ID: 7, Email: "a@example.com"}, twofa.ViaMagic)
	if err != nil || dest != "/home" {
		t.Fatalf("sign in: %q %v", dest, err)
	}
	next := httptest.NewRequest("GET", "/x", nil)
	for _, c := range rr.Result().Cookies() {
		next.AddCookie(c)
	}
	cur, err := k.Current(httptest.NewRecorder(), next)
	if err != nil || cur == nil || cur.ID != 7 || cur.SID == "" {
		t.Fatalf("current: %+v %v", cur, err)
	}
	if k.SIDFrom(next) != cur.SID {
		t.Fatalf("SIDFrom %q, want %q", k.SIDFrom(next), cur.SID)
	}
	out := httptest.NewRecorder()
	k.Logout(out, next)
	after := httptest.NewRequest("GET", "/x", nil)
	for _, c := range rr.Result().Cookies() {
		after.AddCookie(c)
	}
	if cur, _ := k.Current(httptest.NewRecorder(), after); cur != nil {
		t.Fatal("session still valid after logout")
	}
}

func TestUnknownAccountCannotSignIn(t *testing.T) {
	k := newKit(t)
	rr := httptest.NewRecorder()
	if _, err := k.SignIn(rr, httptest.NewRequest("POST", "/auth", nil), Subject{ID: 9, Email: "b@example.com"}, twofa.ViaMagic); err == nil {
		t.Fatal("an account the service does not have was signed in")
	}
	_ = http.StatusOK
}

func passwordForm(email, pw string) *http.Request {
	req := httptest.NewRequest("POST", "/auth/password", strings.NewReader(url.Values{"email": {email}, "password": {pw}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestPasswordLogin(t *testing.T) {
	k := newKit(t)
	hash, err := hashPassword("Correct-Horse-7battery")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.setPassword(7, hash); err != nil {
		t.Fatal(err)
	}
	bad := httptest.NewRecorder()
	k.loginPassword(bad, passwordForm("a@example.com", "wrong password here"))
	if loc := bad.Header().Get("Location"); loc != "/login?e=invalid_login" {
		t.Fatalf("wrong password went to %q", loc)
	}
	if len(bad.Result().Cookies()) != 0 {
		t.Fatal("wrong password set session cookies")
	}
	unknown := httptest.NewRecorder()
	k.loginPassword(unknown, passwordForm("nobody@example.com", "Correct-Horse-7battery"))
	if loc := unknown.Header().Get("Location"); loc != "/login?e=invalid_login" {
		t.Fatalf("unknown account went to %q", loc)
	}
	good := httptest.NewRecorder()
	k.loginPassword(good, passwordForm("A@Example.com", "Correct-Horse-7battery"))
	if loc := good.Header().Get("Location"); loc != "/home" {
		t.Fatalf("correct password went to %q", loc)
	}
	if len(good.Result().Cookies()) == 0 {
		t.Fatal("correct password set no session cookies")
	}
	if !k.VerifyPassword(7, "Correct-Horse-7battery") || k.VerifyPassword(7, "nope") {
		t.Fatal("VerifyPassword disagrees with the stored hash")
	}
}

func TestInactiveAccountCannotUsePassword(t *testing.T) {
	k := newKit(t)
	hash, _ := hashPassword("Correct-Horse-7battery")
	if err := k.setPassword(7, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := k.db.Exec(`UPDATE users SET active=0 WHERE id=7`); err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	k.loginPassword(rr, passwordForm("a@example.com", "Correct-Horse-7battery"))
	if loc := rr.Header().Get("Location"); loc != "/login?e=invalid_login" {
		t.Fatalf("inactive account went to %q", loc)
	}
}

func TestLinkSSO(t *testing.T) {
	k := newKit(t)
	claims := func(sub, email string) ssokit.Claims {
		c := ssokit.NewClaims("https://idp", "app", sub, time.Minute)
		c.Email, c.EmailVerified = email, email != ""
		return c
	}
	created := 0
	create := func(email, lang string) (int64, error) {
		created++
		res, err := k.db.Exec(`INSERT INTO users(email, created_at) VALUES(?, 'x')`, email)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	s, err := k.LinkSSO(claims("11", "a@example.com"), create)
	if err != nil || s.ID != 7 || created != 0 {
		t.Fatalf("adopt existing by verified email: %+v %v created=%d", s, err, created)
	}
	if s, err = k.LinkSSO(claims("11", ""), create); err != nil || s.ID != 7 {
		t.Fatalf("known sub must not need an email: %+v %v", s, err)
	}
	if _, err = k.LinkSSO(claims("12", ""), create); !errors.Is(err, ErrSSONeedsEmail) {
		t.Fatalf("unknown sub without email: %v", err)
	}
	if _, err = k.LinkSSO(claims("12", "a@example.com"), create); !errors.Is(err, ErrSSODenied) {
		t.Fatalf("email already linked to another sub: %v", err)
	}
	if s, err = k.LinkSSO(claims("13", "new@example.com"), create); err != nil || created != 1 || s.ID == 7 {
		t.Fatalf("create new: %+v %v created=%d", s, err, created)
	}
	if _, err := k.db.Exec(`UPDATE users SET active=0 WHERE id=7`); err != nil {
		t.Fatal(err)
	}
	if _, err = k.LinkSSO(claims("11", ""), create); !errors.Is(err, ErrSSODenied) {
		t.Fatalf("a switched off account signed in: %v", err)
	}
}

func TestNoEmailMethodWithoutEmail(t *testing.T) {
	k := newKit(t)
	if _, err := k.db.Exec(`INSERT INTO users(id, email, created_at) VALUES(8, '', 'x')`); err != nil {
		t.Fatal(err)
	}
	a, err := k.row(8)
	if err != nil {
		t.Fatal(err)
	}
	_, enabled := k.methodsFor(a, httptest.NewRequest("GET", "/", nil))
	for _, m := range enabled {
		if m == twofa.MethodEmail {
			t.Fatal("email method offered to an account with no email")
		}
	}
}

func TestMagicLink(t *testing.T) {
	k := newKit(t)
	var link string
	k.cfg.BaseURL = func() string { return "https://x.test" }
	k.cfg.Mail = func(to, subject, title, body, l, button string) error { link = l; return nil }
	r := httptest.NewRequest("POST", "/login", nil)
	if err := k.MagicRequest(r, "nobody@example.com", "/login/verify"); err != nil || link != "" {
		t.Fatalf("unknown address must succeed silently: %v %q", err, link)
	}
	if err := k.MagicRequest(r, "not-an-email", "/login/verify"); !errors.Is(err, ErrMagicEmail) {
		t.Fatalf("bad address: %v", err)
	}
	if err := k.MagicRequest(r, "a@example.com", "/login/verify"); err != nil || link == "" {
		t.Fatalf("request: %v %q", err, link)
	}
	u, _ := url.Parse(link)
	tok := u.Query().Get("token")
	if s, ok, err := k.MagicConsume(tok); err != nil || !ok || s.ID != 7 {
		t.Fatalf("first use: %v %v %+v", err, ok, s)
	}
	if _, ok, err := k.MagicConsume(tok); err != nil || ok {
		t.Fatalf("second use must fail: %v %v", err, ok)
	}
}

func TestConnectingAnotherMethodNeedsProof(t *testing.T) {
	k := newKit(t)
	rr := httptest.NewRecorder()
	if _, err := k.SignIn(rr, httptest.NewRequest("POST", "/auth", nil), Subject{ID: 7, Email: "a@example.com"}, twofa.ViaMagic); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/x", nil)
	for _, c := range rr.Result().Cookies() {
		r.AddCookie(c)
	}
	allowed := func() bool {
		a, err := k.row(7)
		if err != nil {
			t.Fatal(err)
		}
		return k.confirmConnect(r, a)
	}
	if !allowed() {
		t.Fatal("an account with email alone was asked")
	}
	if _, err := k.cfg.DB.Exec(`INSERT INTO user_passkeys(user_id, name, cred_id, credential) VALUES(7, 'k', 'cred', '{}')`); err != nil {
		t.Fatal(err)
	}
	if allowed() {
		t.Fatal("an account with a passkey was not asked")
	}
}
