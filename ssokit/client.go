package ssokit

import (
	"context"
	"crypto/hmac"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	flowTTL    = 10 * time.Minute
	jwksTTL    = 15 * time.Minute
	jwksRetry  = time.Minute
	maxBody    = 1 << 20
	tokenLimit = 10 * time.Second
)

type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	CookieKey    []byte
	CookieName   string
	HTTP         *http.Client
	Leeway       time.Duration
}

// Settings returns the registration the client was built with.
func (c *Client) Settings() Settings {
	base := ""
	if u, err := url.Parse(c.cfg.RedirectURL); err == nil {
		base = u.Scheme + "://" + u.Host
	}
	return Settings{Issuer: c.cfg.Issuer, ClientID: c.cfg.ClientID, ClientSecret: c.cfg.ClientSecret, BaseURL: base}
}

type Client struct {
	cfg  Config
	http *http.Client

	mu        sync.Mutex
	keys      map[string]*mldsa.PublicKey
	fetchedAt time.Time
	triedAt   time.Time
}

type Result struct {
	Claims   Claims
	ReturnTo string
}

type StartOption func(*startOpts)

type startOpts struct {
	prompt string
	hint   string
}

func ForceLogin() StartOption            { return func(o *startOpts) { o.prompt = "login" } }
func Silent() StartOption                { return func(o *startOpts) { o.prompt = "none" } }
func LoginHint(email string) StartOption { return func(o *startOpts) { o.hint = email } }

func New(cfg Config) (*Client, error) {
	cfg.Issuer = strings.TrimRight(strings.TrimSpace(cfg.Issuer), "/")
	if cfg.Issuer == "" || cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.RedirectURL == "" || len(cfg.CookieKey) < 16 {
		return nil, ErrNotConfigure
	}
	if cfg.CookieName == "" {
		cfg.CookieName = "sso_flow"
	}
	if cfg.Leeway == 0 {
		cfg.Leeway = 30 * time.Second
	}
	h := cfg.HTTP
	if h == nil {
		h = &http.Client{Timeout: tokenLimit}
	}
	return &Client{cfg: cfg, http: h, keys: map[string]*mldsa.PublicKey{}}, nil
}

type flowState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	ReturnTo string `json:"r"`
	Exp      int64  `json:"e"`
}

func (c *Client) seal(st flowState) (string, error) {
	raw, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(raw)
	m := hmac.New(sha256.New, c.cfg.CookieKey)
	m.Write([]byte(body))
	return body + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil)), nil
}

func (c *Client) open(v string) (flowState, error) {
	var st flowState
	body, sig, ok := strings.Cut(v, ".")
	if !ok {
		return st, ErrState
	}
	m := hmac.New(sha256.New, c.cfg.CookieKey)
	m.Write([]byte(body))
	want := base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return st, ErrState
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || json.Unmarshal(raw, &st) != nil || time.Now().Unix() > st.Exp {
		return st, ErrState
	}
	return st, nil
}

func (c *Client) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: c.cfg.CookieName, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

func (c *Client) Start(w http.ResponseWriter, r *http.Request, returnTo string, opts ...StartOption) error {
	var o startOpts
	for _, f := range opts {
		f(&o)
	}
	state, err := RandomToken(24)
	if err != nil {
		return fmt.Errorf("sso state: %w", err)
	}
	nonce, err := RandomToken(24)
	if err != nil {
		return fmt.Errorf("sso nonce: %w", err)
	}
	verifier, err := RandomToken(32)
	if err != nil {
		return fmt.Errorf("sso verifier: %w", err)
	}
	sealed, err := c.seal(flowState{State: state, Nonce: nonce, Verifier: verifier, ReturnTo: SafeReturnTo(returnTo), Exp: time.Now().Add(flowTTL).Unix()})
	if err != nil {
		return fmt.Errorf("sso state seal: %w", err)
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", c.cfg.ClientID)
	q.Set("redirect_uri", c.cfg.RedirectURL)
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", ChallengeS256(verifier))
	q.Set("code_challenge_method", "S256")
	if o.prompt != "" {
		q.Set("prompt", o.prompt)
	}
	if o.hint != "" {
		q.Set("login_hint", o.hint)
	}
	c.setCookie(w, sealed, int(flowTTL.Seconds()))
	http.Redirect(w, r, c.cfg.Issuer+AuthorizePath+"?"+q.Encode(), http.StatusSeeOther)
	return nil
}

func (c *Client) Finish(w http.ResponseWriter, r *http.Request) (*Result, error) {
	ck, err := r.Cookie(c.cfg.CookieName)
	c.setCookie(w, "", -1)
	if err != nil {
		return nil, ErrState
	}
	st, err := c.open(ck.Value)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	if q.Get("state") == "" || !hmac.Equal([]byte(q.Get("state")), []byte(st.State)) {
		return nil, ErrState
	}
	if e := q.Get("error"); e != "" {
		switch e {
		case "login_required", "interaction_required":
			return nil, ErrLoginNeeded
		}
		logger.Warn("sso: issuer refused sign-in client=%s error=%s description=%q", c.cfg.ClientID, e, q.Get("error_description"))
		return nil, ErrDenied
	}
	code := q.Get("code")
	if code == "" {
		return nil, ErrState
	}
	raw, err := c.exchange(r.Context(), code, st.Verifier)
	if err != nil {
		return nil, err
	}
	claims, err := c.Verify(r.Context(), raw, st.Nonce)
	if err != nil {
		return nil, err
	}
	return &Result{Claims: claims, ReturnTo: SafeReturnTo(st.ReturnTo)}, nil
}

func (c *Client) exchange(ctx context.Context, code, verifier string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", c.cfg.RedirectURL)
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	form.Set("code_verifier", verifier)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Issuer+TokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("sso token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("sso token exchange client=%s: %w", c.cfg.ClientID, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return "", fmt.Errorf("sso token response read: %w", err)
	}
	var out struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
		Desc    string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("sso token response (status %d) unreadable: %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || out.IDToken == "" {
		return "", fmt.Errorf("sso token exchange refused client=%s status=%d error=%s %s", c.cfg.ClientID, resp.StatusCode, out.Error, out.Desc)
	}
	return out.IDToken, nil
}

func (c *Client) Verify(ctx context.Context, raw, nonce string) (Claims, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return c.key(ctx, kid)
	}, jwt.WithValidMethods([]string{Alg}), jwt.WithIssuer(c.cfg.Issuer), jwt.WithAudience(c.cfg.ClientID), jwt.WithLeeway(c.cfg.Leeway), jwt.WithExpirationRequired())
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %v", ErrToken, err)
	}
	if nonce != "" && !hmac.Equal([]byte(claims.Nonce), []byte(nonce)) {
		return Claims{}, fmt.Errorf("%w: nonce mismatch", ErrToken)
	}
	if claims.RegisteredClaims.Subject == "" {
		return Claims{}, fmt.Errorf("%w: subject missing", ErrToken)
	}
	if claims.Email != "" && !claims.EmailVerified {
		claims.Email = ""
	}
	return claims, nil
}

func (c *Client) key(ctx context.Context, kid string) (*mldsa.PublicKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if k, ok := c.keys[kid]; ok && time.Since(c.fetchedAt) < jwksTTL {
		return k, nil
	}
	if time.Since(c.triedAt) < jwksRetry && len(c.keys) > 0 {
		if k, ok := c.keys[kid]; ok {
			return k, nil
		}
		return nil, errors.New("unknown signing key")
	}
	c.triedAt = time.Now()
	keys, err := c.fetchKeys(ctx)
	if err != nil {
		if k, ok := c.keys[kid]; ok {
			logger.Warn("sso: key refresh failed, using cached key kid=%s: %v", kid, err)
			return k, nil
		}
		return nil, err
	}
	c.keys, c.fetchedAt = keys, time.Now()
	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return nil, errors.New("unknown signing key")
}

func (c *Client) fetchKeys(ctx context.Context) (map[string]*mldsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.Issuer+JWKSPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sso jwks fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sso jwks fetch status %d", resp.StatusCode)
	}
	var doc struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("sso jwks unreadable: %w", err)
	}
	out := map[string]*mldsa.PublicKey{}
	for _, k := range doc.Keys {
		if k.Kty != "AKP" || k.Alg != Alg {
			continue
		}
		raw, err := base64.RawURLEncoding.DecodeString(k.Pub)
		if err != nil {
			logger.Warn("sso: signing key kid=%s is not base64url: %v", k.Kid, err)
			continue
		}
		pub, err := mldsa.NewPublicKey(mldsa.MLDSA87(), raw)
		if err != nil {
			logger.Warn("sso: signing key kid=%s is not a valid %s key: %v", k.Kid, Alg, err)
			continue
		}
		out[k.Kid] = pub
	}
	if len(out) == 0 {
		return nil, errors.New("sso jwks has no usable keys")
	}
	return out, nil
}

func (c *Client) LogoutURL(postLogout string) string {
	q := url.Values{}
	q.Set("client_id", c.cfg.ClientID)
	if postLogout != "" {
		q.Set("post_logout_redirect_uri", postLogout)
	}
	return c.cfg.Issuer + LogoutPath + "?" + q.Encode()
}

// NewInternal builds the sign-in client of a CSuit-hosted product: issuer is the accounts address, secret the one the accounts service registered for id, host the product's own host.
func NewInternal(issuer, id, secret, host string) (*Client, error) {
	sum := sha256.Sum256([]byte("cookie:" + secret))
	return New(Config{Issuer: issuer, ClientID: id, ClientSecret: secret, RedirectURL: "https://" + host + "/sso/callback", CookieKey: sum[:], CookieName: id + "_sso"})
}
