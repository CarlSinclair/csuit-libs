package ssokit

import (
	"crypto/mldsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type fakeIdP struct {
	srv       *httptest.Server
	signer    *Signer
	challenge string
	nonce     string
	verified  bool
	badAud    bool
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	kid, priv, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	sg, err := NewSigner(kid, priv)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{signer: sg, verified: true}
	mux := http.NewServeMux()
	mux.HandleFunc(JWKSPath, func(w http.ResponseWriter, r *http.Request) {
		doc, err := JWKS(map[string]*mldsa.PublicKey{sg.KID: sg.Public()})
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(doc)
	})
	mux.HandleFunc(TokenPath, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if !VerifyPKCE(f.challenge, r.FormValue("code_verifier")) || r.FormValue("client_secret") != "sekret" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		aud := "app"
		if f.badAud {
			aud = "other"
		}
		c := NewClaims(f.srv.URL, aud, "42", time.Minute)
		c.Email, c.EmailVerified, c.Nonce = "a@example.com", f.verified, f.nonce
		raw, err := sg.Sign(c)
		if err != nil {
			t.Error(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": raw, "token_type": "Bearer"})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func newClient(t *testing.T, f *fakeIdP) *Client {
	t.Helper()
	c, err := New(Config{Issuer: f.srv.URL, ClientID: "app", ClientSecret: "sekret", RedirectURL: "https://app.example/sso/callback", CookieKey: []byte("0123456789abcdef0123"), HTTP: f.srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func startFlow(t *testing.T, c *Client, f *fakeIdP, returnTo string) (*http.Cookie, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := c.Start(rec, httptest.NewRequest(http.MethodGet, "/sso/start", nil), returnTo); err != nil {
		t.Fatal(err)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	q := loc.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "app" {
		t.Fatalf("bad authorize query %v", q)
	}
	f.challenge, f.nonce = q.Get("code_challenge"), q.Get("nonce")
	return rec.Result().Cookies()[0], q.Get("state")
}

func callback(c *Client, ck *http.Cookie, state string) (*Result, error) {
	r := httptest.NewRequest(http.MethodGet, "/sso/callback?code=abc&state="+url.QueryEscape(state), nil)
	r.AddCookie(ck)
	return c.Finish(httptest.NewRecorder(), r)
}

func TestFullFlow(t *testing.T) {
	f := newFakeIdP(t)
	c := newClient(t, f)
	ck, state := startFlow(t, c, f, "/dashboard?x=1")
	res, err := callback(c, ck, state)
	if err != nil {
		t.Fatal(err)
	}
	if res.Claims.Email != "a@example.com" || res.Claims.Subject() != "42" || res.ReturnTo != "/dashboard?x=1" {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestStateMismatchAndTamper(t *testing.T) {
	f := newFakeIdP(t)
	c := newClient(t, f)
	ck, _ := startFlow(t, c, f, "/")
	if _, err := callback(c, ck, "wrong"); err != ErrState {
		t.Fatalf("want ErrState, got %v", err)
	}
	ck2, state := startFlow(t, c, f, "/")
	ck2.Value = ck2.Value[:len(ck2.Value)-2] + "xx"
	if _, err := callback(c, ck2, state); err != ErrState {
		t.Fatalf("tampered cookie accepted: %v", err)
	}
}

func TestDropsUnverifiedEmailAndRejectsWrongAudience(t *testing.T) {
	f := newFakeIdP(t)
	c := newClient(t, f)
	f.verified = false
	ck, state := startFlow(t, c, f, "/")
	res, err := callback(c, ck, state)
	if err != nil || res.Claims.Email != "" {
		t.Fatalf("unverified email must be dropped, not trusted: %v %+v", err, res)
	}
	f.verified, f.badAud = true, true
	ck, state = startFlow(t, c, f, "/")
	if _, err := callback(c, ck, state); err == nil {
		t.Fatal("wrong audience accepted")
	}
}

func TestIssuerErrors(t *testing.T) {
	f := newFakeIdP(t)
	c := newClient(t, f)
	ck, state := startFlow(t, c, f, "/")
	r := httptest.NewRequest(http.MethodGet, "/cb?error=login_required&state="+state, nil)
	r.AddCookie(ck)
	if _, err := c.Finish(httptest.NewRecorder(), r); err != ErrLoginNeeded {
		t.Fatalf("want ErrLoginNeeded, got %v", err)
	}
	ck, state = startFlow(t, c, f, "/")
	r = httptest.NewRequest(http.MethodGet, "/cb?error=access_denied&state="+state, nil)
	r.AddCookie(ck)
	if _, err := c.Finish(httptest.NewRecorder(), r); err != ErrDenied {
		t.Fatalf("want ErrDenied, got %v", err)
	}
}

func TestForeignKeyAndAlgorithmAreRefused(t *testing.T) {
	f := newFakeIdP(t)
	c := newClient(t, f)
	claims := NewClaims(f.srv.URL, "app", "42", time.Minute)
	_, priv, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewSigner(f.signer.KID, priv)
	if err != nil {
		t.Fatal(err)
	}
	forged, err := other.Sign(claims)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Verify(t.Context(), forged, ""); err == nil {
		t.Fatal("a token signed with another key was accepted")
	}
	hs := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	hs.Header["kid"] = f.signer.KID
	raw, err := hs.SignedString(f.signer.Public().Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Verify(t.Context(), raw, ""); err == nil {
		t.Fatal("a token with another algorithm was accepted")
	}
	good, err := f.signer.Sign(claims)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Verify(t.Context(), good, ""); err != nil {
		t.Fatal(err)
	}
}

func TestSafeReturnTo(t *testing.T) {
	for in, want := range map[string]string{"/a?b=1": "/a?b=1", "//evil.com": "/", "https://evil.com": "/", "/\\evil": "/", "": "/", "/ok\r\nx": "/"} {
		if got := SafeReturnTo(in); got != want {
			t.Errorf("SafeReturnTo(%q) = %q want %q", in, got, want)
		}
	}
}

func TestRedirectAllowed(t *testing.T) {
	pats := []string{"https://app.example/sso/callback", "https://*.shop.example/sso/callback"}
	ok := []string{"https://app.example/sso/callback", "https://acme.shop.example/sso/callback"}
	bad := []string{"http://app.example/sso/callback", "https://app.example/sso/callback2", "https://a.b.shop.example/sso/callback", "https://shop.example/sso/callback", "https://evilshop.example/sso/callback", "https://acme.shop.example/other", "https://u@app.example/sso/callback"}
	for _, u := range ok {
		if !RedirectAllowed(pats, u) {
			t.Errorf("%s should be allowed", u)
		}
	}
	for _, u := range bad {
		if RedirectAllowed(pats, u) {
			t.Errorf("%s should be refused", u)
		}
	}
}

func TestNotConfigured(t *testing.T) {
	if _, err := New(Config{}); err != ErrNotConfigure {
		t.Fatalf("want ErrNotConfigure, got %v", err)
	}
}
