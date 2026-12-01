package authkit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/session"
	"github.com/CarlSinclair/csuit-libs/sessionstore"
	"github.com/google/uuid"
)

const defaultRefreshGrace = 60 * time.Second

// CookieSessions is the browser session scheme the CSuit services share: a
// short access JWT cookie, a rotating refresh JWT cookie, and one
// refresh_tokens row per device kept in the service's own database. Set the
// exported fields, then call Init once before use.
type CookieSessions struct {
	Secret      string
	DB          func() *sql.DB
	AccessName  string
	RefreshName string
	TTL         func() time.Duration
	SameSite    http.SameSite
	Secure      func(r *http.Request) bool
	Tag         string

	// Read and Write replace the plain cookies for services that keep the
	// session tokens inside a cookie of their own. Write receives an empty
	// value to remove a token.
	Read  func(r *http.Request, name string) string
	Write func(w http.ResponseWriter, r *http.Request, name, value string)

	// OnNewDevice runs after a session starts from a browser the user has no
	// other live session on.
	OnNewDevice func(userID int64)

	Kit   *Service
	MySQL bool
	Mgr   *session.Manager
	Ref   *session.Refresher
}

func (c *CookieSessions) Init() error {
	if err := CheckSecret(c.Secret); err != nil {
		return err
	}
	if c.DB == nil || c.AccessName == "" || c.RefreshName == "" || c.TTL == nil {
		return errors.New("authkit: CookieSessions needs DB, AccessName, RefreshName and TTL")
	}
	if c.SameSite == 0 {
		c.SameSite = http.SameSiteLaxMode
	}
	if c.Tag == "" {
		c.Tag = "session"
	}
	store := &sessionstore.Store{DB: c.DB, MySQL: c.MySQL}
	c.Mgr = &session.Manager{Store: store, CacheTTL: AccessTokenDuration, CacheDisabled: true}
	c.Ref = &session.Refresher{Store: store, Sessions: c.Mgr, Grace: defaultRefreshGrace}
	c.Kit = &Service{DB: c.DB, Secret: func() string { return c.Secret }, Sessions: c.Mgr}
	return nil
}

// CSRF is a token derived from the session id, so it needs no storage.
func (c *CookieSessions) CSRF(key string) string {
	return SignPayload(c.Secret, "csrf:"+key)[:32]
}

func (c *CookieSessions) secure(r *http.Request) bool {
	if c.Secure == nil {
		return true
	}
	return c.Secure(r)
}

func (c *CookieSessions) read(r *http.Request, name string) string {
	if c.Read != nil {
		return c.Read(r, name)
	}
	if ck, err := r.Cookie(name); err == nil {
		return ck.Value
	}
	return ""
}

func (c *CookieSessions) set(w http.ResponseWriter, r *http.Request, name, value string) {
	if c.Write != nil {
		c.Write(w, r, name, value)
		return
	}
	ck := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: c.secure(r), SameSite: c.SameSite}
	if value == "" {
		ck.MaxAge = -1
	} else {
		ck.MaxAge = int(c.TTL().Seconds())
	}
	http.SetCookie(w, ck)
}

func (c *CookieSessions) setPair(w http.ResponseWriter, r *http.Request, access, refresh string) {
	if access != "" {
		c.set(w, r, c.AccessName, access)
	}
	if refresh != "" {
		c.set(w, r, c.RefreshName, refresh)
	}
}

// Clear expires both cookies.
func (c *CookieSessions) Clear(w http.ResponseWriter, r *http.Request) {
	c.set(w, r, c.AccessName, "")
	c.set(w, r, c.RefreshName, "")
}

// Start opens a new session for the user and sets both cookies. It returns the
// session id. It also prunes the user's expired and long-superseded tokens.
func (c *CookieSessions) Start(w http.ResponseWriter, r *http.Request, userID int64, location string) (string, error) {
	sid := uuid.NewString()
	device := DeviceTag(r.UserAgent())
	minted, err := c.Kit.MintRefreshFor(userID, sid, device, c.TTL())
	if err != nil {
		return "", fmt.Errorf("mint refresh user=%d: %w", userID, err)
	}
	access, err := c.Kit.GenerateAccessToken(userID, sid)
	if err != nil {
		return "", fmt.Errorf("mint access user=%d: %w", userID, err)
	}
	stored := DeviceLabel(r.UserAgent())
	if len(location) > 80 {
		location = location[:80]
	}
	newDevice := c.OnNewDevice != nil && c.unseenDevice(userID, stored)
	now := time.Now().UTC()
	if _, err := c.DB().Exec(`INSERT INTO refresh_tokens(user_id, token_hash, expires_at, user_agent, location, sid, started_at) VALUES(?,?,?,?,?,?,?)`,
		userID, minted.Hash, minted.Expires.UTC(), stored, location, sid, now); err != nil {
		return "", fmt.Errorf("create session user=%d: %w", userID, err)
	}
	if _, err := c.DB().Exec(`DELETE FROM refresh_tokens WHERE user_id = ? AND (expires_at < ? OR (superseded_at IS NOT NULL AND superseded_at < ?))`,
		userID, now, now.Add(-time.Hour).Format("2006-01-02 15:04:05")); err != nil {
		logger.Error("%s: prune refresh tokens user=%d: %v", c.Tag, userID, err)
	}
	c.setPair(w, r, access, minted.Token)
	if newDevice {
		c.OnNewDevice(userID)
	}
	return sid, nil
}

func (c *CookieSessions) unseenDevice(userID int64, label string) bool {
	rows, err := c.DB().Query(`SELECT user_agent FROM refresh_tokens WHERE user_id = ? AND sid <> '' AND superseded_at IS NULL AND expires_at > ?`, userID, time.Now().UTC())
	if err != nil {
		logger.Error("%s: new-device check user=%d: %v", c.Tag, userID, err)
		return false
	}
	defer rows.Close()
	total, same := 0, 0
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			logger.Error("%s: new-device scan user=%d: %v", c.Tag, userID, err)
			return false
		}
		total++
		if v == label {
			same++
		}
	}
	if err := rows.Err(); err != nil {
		logger.Error("%s: new-device read user=%d: %v", c.Tag, userID, err)
		return false
	}
	return total > 0 && same == 0
}

// Identify checks an access cookie value and returns who it belongs to. ok is
// false for a bad, expired or revoked token; err is set only for a lookup failure.
func (c *CookieSessions) Identify(ctx context.Context, raw string) (userID int64, sid string, ok bool, err error) {
	if raw == "" {
		return 0, "", false, nil
	}
	claims, perr := ParseHS256(c.Secret, raw)
	if perr != nil || claims["scope"] != "access" {
		return 0, "", false, nil
	}
	uid, cerr := ClaimInt64(claims["user_id"])
	sid, _ = claims["sid"].(string)
	if cerr != nil || sid == "" {
		return 0, "", false, nil
	}
	alive, lerr := c.Mgr.Valid(ctx, uid, sid)
	if lerr != nil {
		return 0, "", false, fmt.Errorf("session lookup user=%d: %w", uid, lerr)
	}
	return uid, sid, alive, nil
}

// SIDFrom returns the session id of the request's access cookie even when the
// token has expired, for logout and session lists.
func (c *CookieSessions) SIDFrom(r *http.Request) (userID int64, sid string) {
	if v := c.read(r, c.AccessName); v != "" {
		if claims, err := UnverifiedClaims(v); err == nil {
			sid, _ = claims["sid"].(string)
			userID, _ = ClaimInt64(claims["user_id"])
		}
	}
	return userID, sid
}

// RefreshRequest renews an expired access cookie from the refresh cookie and
// rewrites the request's Cookie header so the handlers behind it see the new one.
func (c *CookieSessions) RefreshRequest(w http.ResponseWriter, r *http.Request) {
	if v := c.read(r, c.AccessName); v != "" {
		if _, _, ok, _ := c.Identify(r.Context(), v); ok {
			return
		}
	}
	rv := c.read(r, c.RefreshName)
	if rv == "" {
		return
	}
	access := c.Renew(w, r, rv)
	if access == "" {
		return
	}
	var parts []string
	for _, ck := range r.Cookies() {
		if ck.Name != c.AccessName {
			parts = append(parts, ck.Name+"="+ck.Value)
		}
	}
	parts = append(parts, c.AccessName+"="+access)
	r.Header.Set("Cookie", strings.Join(parts, "; "))
}

// Middleware runs RefreshRequest before every request.
func (c *CookieSessions) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.RefreshRequest(w, r)
		next.ServeHTTP(w, r)
	})
}

// Renew rotates the refresh token and returns a fresh access token, or "".
func (c *CookieSessions) Renew(w http.ResponseWriter, r *http.Request, refreshTok string) string {
	access, _, _, _ := c.renew(w, r, refreshTok)
	return access
}

func (c *CookieSessions) renew(w http.ResponseWriter, r *http.Request, refreshTok string) (access string, userID int64, sid string, err error) {
	claims, err := ParseHS256(c.Secret, refreshTok)
	if err != nil || claims["scope"] != "refresh" {
		c.Clear(w, r)
		return "", 0, "", nil
	}
	tokenDevice, _ := claims["ua"].(string)
	device := DeviceTag(r.UserAgent())
	out, err := c.Ref.Refresh(r.Context(), HashToken(refreshTok),
		func() bool { return tokenDevice != "" && tokenDevice == device },
		func(uid int64, sid string) (session.Minted, error) {
			return c.Kit.MintRefreshFor(uid, sid, device, c.TTL())
		})
	switch {
	case errors.Is(err, session.ErrRefreshInvalid), errors.Is(err, session.ErrRefreshReused):
		c.Clear(w, r)
		return "", 0, "", nil
	case err != nil:
		logger.Error("%s: session refresh failed: %v", c.Tag, err)
		return "", 0, "", fmt.Errorf("refresh session: %w", err)
	}
	access, err = c.Kit.GenerateAccessToken(out.UserID, out.SID)
	if err != nil {
		logger.Error("%s: access mint failed user=%d: %v", c.Tag, out.UserID, err)
		return "", 0, "", fmt.Errorf("mint access user=%d: %w", out.UserID, err)
	}
	c.setPair(w, r, access, out.NewToken)
	return access, out.UserID, out.SID, nil
}

// Resolve identifies the request's user from the access token, renewing it
// from the refresh token when it has expired. ok is false when nobody is
// signed in; err is set only for a lookup failure.
func (c *CookieSessions) Resolve(w http.ResponseWriter, r *http.Request) (userID int64, sid string, ok bool, err error) {
	if v := c.read(r, c.AccessName); v != "" {
		if uid, s, alive, ierr := c.Identify(r.Context(), v); ierr != nil {
			return 0, "", false, ierr
		} else if alive {
			return uid, s, true, nil
		}
	}
	rv := c.read(r, c.RefreshName)
	if rv == "" {
		return 0, "", false, nil
	}
	access, uid, s, rerr := c.renew(w, r, rv)
	if rerr != nil {
		return 0, "", false, rerr
	}
	return uid, s, access != "", nil
}

// End revokes the request's session and clears the cookies. The session is
// found from the access cookie, or from the refresh cookie when that has expired.
func (c *CookieSessions) End(w http.ResponseWriter, r *http.Request) {
	uid, sid := c.SIDFrom(r)
	if sid == "" {
		if rv := c.read(r, c.RefreshName); rv != "" {
			if err := c.DB().QueryRow(`SELECT sid, user_id FROM refresh_tokens WHERE token_hash = ?`, HashToken(rv)).Scan(&sid, &uid); err != nil && !errors.Is(err, sql.ErrNoRows) {
				logger.Error("%s: find session to end: %v", c.Tag, err)
			}
		}
	}
	if sid != "" {
		if err := c.Mgr.Revoke(r.Context(), uid, sid); err != nil {
			logger.Error("%s: revoke session user=%d: %v", c.Tag, uid, err)
		}
	}
	c.Clear(w, r)
}

// Others signs the user out everywhere except keepSID and returns how many
// other sessions there were.
func (c *CookieSessions) Others(ctx context.Context, userID int64, keepSID string) (int64, error) {
	var n int64
	if err := c.DB().QueryRowContext(ctx, `SELECT COUNT(DISTINCT sid) FROM refresh_tokens WHERE user_id=? AND sid<>'' AND sid<>?`, userID, keepSID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count other sessions user=%d: %w", userID, err)
	}
	if err := c.Mgr.RevokeAll(ctx, userID, keepSID); err != nil {
		return 0, fmt.Errorf("revoke other sessions user=%d: %w", userID, err)
	}
	return n, nil
}

// Listed is one device session as shown on an account page.
type Listed struct {
	SID       string
	UserAgent string
	Location  string
	Started   time.Time
	Expires   time.Time
	Current   bool
}

// List returns the user's live sessions, newest first.
func (c *CookieSessions) List(ctx context.Context, userID int64, currentSID string) ([]Listed, error) {
	rows, err := c.DB().QueryContext(ctx, `SELECT sid, started_at, expires_at, user_agent, location FROM refresh_tokens WHERE user_id=? AND superseded_at IS NULL AND sid<>'' AND expires_at > ? ORDER BY started_at DESC`, userID, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("list sessions user=%d: %w", userID, err)
	}
	defer rows.Close()
	var out []Listed
	for rows.Next() {
		var l Listed
		var started, expires sql.NullTime
		if err := rows.Scan(&l.SID, &started, &expires, &l.UserAgent, &l.Location); err != nil {
			return nil, fmt.Errorf("scan session user=%d: %w", userID, err)
		}
		l.Started, l.Expires, l.Current = started.Time, expires.Time, l.SID == currentSID
		out = append(out, l)
	}
	return out, rows.Err()
}
