package ssokit

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

const (
	AuthorizePath = "/authorize"
	TokenPath     = "/token"
	JWKSPath      = "/.well-known/jwks.json"
	UserinfoPath  = "/userinfo"
	LogoutPath    = "/logout"
)

var (
	ErrDenied       = errors.New("ssokit: the account service refused the sign-in")
	ErrLoginNeeded  = errors.New("ssokit: no active account session")
	ErrState        = errors.New("ssokit: sign-in state is missing, expired or does not match")
	ErrToken        = errors.New("ssokit: the identity token is not valid")
	ErrUnverified   = errors.New("ssokit: the account email is not verified")
	ErrNotConfigure = errors.New("ssokit: single sign-on is not configured")
)

type Claims struct {
	jwt.RegisteredClaims
	Email         string   `json:"email"`
	EmailVerified bool     `json:"email_verified"`
	Name          string   `json:"name,omitempty"`
	Handle        string   `json:"preferred_username,omitempty"`
	Lang          string   `json:"lang,omitempty"`
	Nonce         string   `json:"nonce,omitempty"`
	AuthTime      int64    `json:"auth_time,omitempty"`
	AMR           []string `json:"amr,omitempty"`
	UID           string   `json:"uid,omitempty"`
}

func (c Claims) Subject() string { return c.RegisteredClaims.Subject }

func RandomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func ChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func VerifyPKCE(challenge, verifier string) bool {
	if challenge == "" || verifier == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(challenge), []byte(ChallengeS256(verifier))) == 1
}

func SafeReturnTo(v string) string {
	if v == "" || v[0] != '/' || strings.HasPrefix(v, "//") || strings.HasPrefix(v, "/\\") || strings.ContainsAny(v, "\r\n") {
		return "/"
	}
	return v
}

func RedirectAllowed(patterns []string, uri string) bool {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if p == uri {
			return true
		}
		pu, err := url.Parse(p)
		if err != nil || pu.Scheme != "https" || !strings.HasPrefix(pu.Host, "*.") {
			continue
		}
		suffix := pu.Host[1:]
		if !strings.HasSuffix(u.Host, suffix) {
			continue
		}
		label := strings.TrimSuffix(u.Host, suffix)
		if label == "" || strings.Contains(label, ".") || strings.Contains(label, ":") {
			continue
		}
		if u.Path == pu.Path && u.RawQuery == pu.RawQuery {
			return true
		}
	}
	return false
}
