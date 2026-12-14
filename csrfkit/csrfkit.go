// Package csrfkit is the one CSRF guard every product uses. The token is an
// HMAC of the signed-in session id (or, before sign-in, of a random browser
// cookie), so it needs no storage and cannot be forged from a sibling
// subdomain. Unsafe requests must send it in the X-CSRF-Token header or the
// csrf_token form field, and a present Origin or Sec-Fetch-Site must be same-site.
package csrfkit

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	CookieName = "csrf_token"
	HeaderName = "X-CSRF-Token"
	FieldName  = "csrf_token"
	MetaName   = "csrf-token"

	cookieMaxAge = 30 * 24 * time.Hour
	baseLen      = 32
)

type Guard struct {
	Secret    string
	SessionID func(r *http.Request) string
	Exempt    func(r *http.Request) bool
	Passive   func(r *http.Request) bool
	Reject    func(w http.ResponseWriter, r *http.Request, reason string) bool
	ReadBase  func(r *http.Request) string
	WriteBase func(w http.ResponseWriter, r *http.Request, value string)
	Secure    func(r *http.Request) bool
	Tag       string
}

type ctxKey struct{}

var errSecret = errors.New("csrfkit: Secret must be at least 32 characters")

func (g *Guard) Check() error {
	if len(strings.TrimSpace(g.Secret)) < 32 {
		return errSecret
	}
	return nil
}

func (g *Guard) secure(r *http.Request) bool {
	if g.Secure != nil {
		return g.Secure(r)
	}
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (g *Guard) tag() string {
	if g.Tag != "" {
		return g.Tag
	}
	return "csrf"
}

func (g *Guard) sign(binding string) string {
	m := hmac.New(sha256.New, []byte(g.Secret))
	m.Write([]byte("csrfkit/v1:" + binding))
	return hex.EncodeToString(m.Sum(nil))[:48]
}

func (g *Guard) base(w http.ResponseWriter, r *http.Request) string {
	if g.ReadBase != nil && g.WriteBase != nil {
		if v := g.ReadBase(r); len(v) == baseLen && isHex(v) {
			return v
		}
	} else if c, err := r.Cookie(CookieName); err == nil && len(c.Value) == baseLen && isHex(c.Value) {
		return c.Value
	}
	b := make([]byte, baseLen/2)
	if _, err := rand.Read(b); err != nil {
		logger.Error("%s: csrf cookie id generation failed: %v", g.tag(), err)
		return ""
	}
	v := hex.EncodeToString(b)
	if g.WriteBase != nil && g.ReadBase != nil {
		g.WriteBase(w, r, v)
		return v
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: v, Path: "/", HttpOnly: true, Secure: g.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: int(cookieMaxAge.Seconds()),
	})
	return v
}

func isHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions || m == http.MethodTrace
}

func (g *Guard) tokenFor(r *http.Request, base string) string {
	if g.SessionID != nil {
		if sid := g.SessionID(r); sid != "" {
			return g.sign("s:" + sid)
		}
	}
	if base == "" {
		return ""
	}
	return g.sign("b:" + base)
}

// TokenForSession is the token a request signed in under session id sid must
// present, for a handler that starts a session and has to hand the page its
// token before the next request can carry the new cookie.
func (g *Guard) TokenForSession(sid string) string { return g.sign("s:" + sid) }

func (g *Guard) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.Passive != nil && g.Passive(r) && safeMethod(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		base := g.base(w, r)
		tok := g.tokenFor(r, base)
		if tok != "" {
			w.Header().Set(HeaderName, tok)
		}
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, tok))
		if safeMethod(r.Method) || (g.Exempt != nil && g.Exempt(r)) {
			next.ServeHTTP(w, r)
			return
		}
		if reason := g.verify(r, tok); reason != "" {
			logger.Warn("%s: CSRF rejected path=%s method=%s loc=%s reason=%s", g.tag(), r.URL.Path, r.Method, logger.LocationFromRequest(r), reason)
			if g.Reject != nil && g.Reject(w, r, reason) {
				return
			}
			if strings.Contains(r.Header.Get("Accept"), "application/json") || strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "csrf"})
				return
			}
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (g *Guard) verify(r *http.Request, want string) string {
	if want == "" {
		return "no token could be derived"
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return "cross-site fetch"
	}
	if o := r.Header.Get("Origin"); o != "" && o != "null" {
		u, err := url.Parse(o)
		if err != nil || !sameHost(u.Host, r) {
			return "origin mismatch"
		}
	} else if o == "null" && r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		return "opaque origin"
	}
	got := r.Header.Get(HeaderName)
	if got == "" {
		got = r.PostFormValue(FieldName)
	}
	if got == "" {
		return "token missing"
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return "token mismatch"
	}
	return ""
}

func sameHost(host string, r *http.Request) bool {
	if strings.EqualFold(host, r.Host) {
		return true
	}
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
		for _, h := range strings.Split(fh, ",") {
			if strings.EqualFold(host, strings.TrimSpace(h)) {
				return true
			}
		}
	}
	return false
}

// Token returns the token for the current request, for templates and JSON bootstraps.
func Token(r *http.Request) string {
	v, _ := r.Context().Value(ctxKey{}).(string)
	return v
}

// Handler answers with {"token": ...} so a single-page app can fetch the token.
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": Token(r)})
	})
}
