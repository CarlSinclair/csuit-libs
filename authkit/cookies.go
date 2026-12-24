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

// CookieSessions is the browser session scheme the CSuit services share: one
// signed session cookie whose token is rotated once it is older than
// RotateAfter (default AccessTokenDuration), and one refresh_tokens row per device kept in the
// service's own database. Rotation reuses the row's hash, so a replayed old
// token is detected and ends the session. Set the exported fields, then call
// Init once before use.
type CookieSessions struct {
	Secret   string
	DB       func() *sql.DB
	Name     string
	TTL      func() time.Duration
	SameSite http.SameSite
	Secure   func(r *http.Request) bool
	Tag      string

	// Stay lets the user pick the session lifetime on the login page (the
	// stay field or X-Stay header, see StaySelect). TTL is the default for
	// users who have not chosen.
	Stay bool

	// RotateAfter is the age at which the token is replaced on use. Zero means
	// AccessTokenDuration; a negative value rotates on every request.
	RotateAfter time.Duration

	// Read and Write replace the plain cookie for services that keep the
	// session token inside a cookie of their own. Write receives an empty
	// value to remove the token.
	Read  func(r *http.Request, name string) string
	Write func(w http.ResponseWriter, r *http.Request, name, value string)

	// OnNewDevice runs after a session starts from a browser the user has no
	// other live session on.
	OnNewDevice func(userID int64)

	Kit   *Service
	MySQL bool
	// Mgr may be set before Init by a service that already shares one manager
	// across its code; otherwise Init builds it.
	Mgr *session.Manager
	Ref *session.Refresher
}

func (c *CookieSessions) Init() error {
	if err := CheckSecret(c.Secret); err != nil {
		return err
	}
	if c.DB == nil || c.Name == "" || c.TTL == nil {
		return errors.New("authkit: CookieSessions needs DB, Name and TTL")
	}
	if c.SameSite == 0 {
		c.SameSite = http.SameSiteLaxMode
	}
	if c.Tag == "" {
		c.Tag = "session"
	}
	store := &sessionstore.Store{DB: c.DB, MySQL: c.MySQL}
	if c.Mgr == nil {
		c.Mgr = &session.Manager{Store: store, CacheTTL: AccessTokenDuration, CacheDisabled: true}
	}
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

func (c *CookieSessions) set(w http.ResponseWriter, r *http.Request, name, value string, ttl time.Duration) {
	if c.Write != nil {
		c.Write(w, r, name, value)
		return
	}
	ck := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: c.secure(r), SameSite: c.SameSite}
	if value == "" {
		ck.MaxAge = -1
	} else {
		ck.MaxAge = int(ttl.Seconds())
	}
	http.SetCookie(w, ck)
}

// Clear expires the session cookie.
func (c *CookieSessions) Clear(w http.ResponseWriter, r *http.Request) {
	c.set(w, r, c.Name, "", 0)
}

// Adopt sets the session cookie from a refresh token minted elsewhere (a child
// session issued under a parent), with the lifetime the token was minted for.
func (c *CookieSessions) Adopt(w http.ResponseWriter, r *http.Request, token string, ttl time.Duration) {
	c.set(w, r, c.Name, token, ttl)
}

// Logout returns a handler that revokes the request's session, clears its
// cookie and any extra cookies named, and redirects to to.
func (c *CookieSessions) Logout(to string, extra ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c.End(w, r)
		for _, name := range extra {
			c.set(w, r, name, "", 0)
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
	}
}

// Start opens a new session for the user and sets the cookie. It returns the
// session id. It also prunes the user's expired and long-superseded tokens.
func (c *CookieSessions) Start(w http.ResponseWriter, r *http.Request, userID int64, location string) (string, error) {
	sid := uuid.NewString()
	device := DeviceTag(r.UserAgent())
	ttl := c.TTL()
	if c.Stay {
		if chosen, ok := StayCookieTTL(w, r); ok {
			ttl = chosen
		}
	}
	minted, err := c.Kit.MintRefreshFor(userID, sid, device, ttl)
	if err != nil {
		return "", fmt.Errorf("mint refresh user=%d: %w", userID, err)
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
	c.set(w, r, c.Name, minted.Token, ttl)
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

// Identify checks a session cookie value and returns who it belongs to. ok is
// false for a bad, expired or revoked token; err is set only for a lookup
// failure. It never rotates the token.
func (c *CookieSessions) Identify(ctx context.Context, raw string) (userID int64, sid string, ok bool, err error) {
	uid, sid, _, ok, err := c.check(ctx, raw)
	return uid, sid, ok, err
}

func (c *CookieSessions) check(ctx context.Context, raw string) (userID int64, sid string, issued time.Time, ok bool, err error) {
	if raw == "" {
		return 0, "", time.Time{}, false, nil
	}
	claims, perr := ParseHS256(c.Secret, raw)
	if perr != nil || claims["scope"] != "refresh" {
		return 0, "", time.Time{}, false, nil
	}
	uid, cerr := ClaimInt64(claims["user_id"])
	sid, _ = claims["sid"].(string)
	if cerr != nil || sid == "" {
		return 0, "", time.Time{}, false, nil
	}
	iat, _ := ClaimInt64(claims["iat"])
	alive, lerr := c.Mgr.Valid(ctx, uid, sid)
	if lerr != nil {
		return 0, "", time.Time{}, false, fmt.Errorf("session lookup user=%d: %w", uid, lerr)
	}
	return uid, sid, time.Unix(iat, 0), alive, nil
}

// Current identifies the request's user without touching the cookie, for
// callers that cannot write a response.
func (c *CookieSessions) Current(r *http.Request) (userID int64, sid string, ok bool, err error) {
	return c.Identify(r.Context(), c.read(r, c.Name))
}

// SIDFrom returns the session id of the request's cookie even when the token
// has expired, for logout and session lists.
func (c *CookieSessions) SIDFrom(r *http.Request) (userID int64, sid string) {
	if v := c.read(r, c.Name); v != "" {
		if claims, err := UnverifiedClaims(v); err == nil {
			sid, _ = claims["sid"].(string)
			userID, _ = ClaimInt64(claims["user_id"])
		}
	}
	return userID, sid
}

// EndOthers ends every session of the user except the one this request came in
// on, after a password or second-factor change.
func (c *CookieSessions) EndOthers(r *http.Request, userID int64) error {
	_, keep := c.SIDFrom(r)
	if err := c.Mgr.RevokeAll(r.Context(), userID, keep); err != nil {
		return fmt.Errorf("ending the other sessions of user %d: %w", userID, err)
	}
	return nil
}

// RefreshRequest rotates a token older than AccessTokenDuration and rewrites
// the request's Cookie header so the handlers behind it see the new one.
func (c *CookieSessions) RefreshRequest(w http.ResponseWriter, r *http.Request) {
	_, _, _, fresh, err := c.resolve(w, r)
	if err != nil {
		logger.Error("%s: session refresh before handler failed loc=%s: %v", c.Tag, logger.LocationFromRequest(r), err)
		return
	}
	if fresh == "" || c.Read != nil {
		return
	}
	var parts []string
	for _, ck := range r.Cookies() {
		if ck.Name != c.Name {
			parts = append(parts, ck.Name+"="+ck.Value)
		}
	}
	parts = append(parts, c.Name+"="+fresh)
	r.Header.Set("Cookie", strings.Join(parts, "; "))
}

// Middleware runs RefreshRequest before every request.
func (c *CookieSessions) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.RefreshRequest(w, r)
		next.ServeHTTP(w, r)
	})
}

func (c *CookieSessions) rotate(w http.ResponseWriter, r *http.Request, token string) (fresh string, userID int64, sid string, ok bool, err error) {
	claims, err := ParseHS256(c.Secret, token)
	if err != nil || claims["scope"] != "refresh" {
		c.Clear(w, r)
		return "", 0, "", false, nil
	}
	tokenDevice, _ := claims["ua"].(string)
	device := DeviceTag(r.UserAgent())
	ttl := c.TTL()
	if dur, derr := ClaimInt64(claims["dur"]); derr == nil && dur > 0 && time.Duration(dur)*time.Second <= MaxRefreshDuration {
		ttl = time.Duration(dur) * time.Second
	}
	out, err := c.Ref.Refresh(r.Context(), HashToken(token),
		func() bool { return tokenDevice != "" && tokenDevice == device },
		func(uid int64, sid string) (session.Minted, error) {
			return c.Kit.MintRefreshFor(uid, sid, device, ttl)
		})
	switch {
	case errors.Is(err, session.ErrRefreshInvalid):
		logger.Warn("%s: session_rejected loc=%s", c.Tag, logger.LocationFromRequest(r))
		c.Clear(w, r)
		return "", 0, "", false, nil
	case errors.Is(err, session.ErrRefreshReused):
		logger.Warn("%s: session_reuse_detected loc=%s", c.Tag, logger.LocationFromRequest(r))
		c.Clear(w, r)
		return "", 0, "", false, nil
	case err != nil:
		logger.Error("%s: session refresh failed: %v", c.Tag, err)
		return "", 0, "", false, fmt.Errorf("refresh session: %w", err)
	}
	if out.NewToken != "" {
		c.set(w, r, c.Name, out.NewToken, ttl)
	}
	return out.NewToken, out.UserID, out.SID, true, nil
}

func (c *CookieSessions) rotateAfter() time.Duration {
	if c.RotateAfter == 0 {
		return AccessTokenDuration
	}
	return c.RotateAfter
}

func (c *CookieSessions) resolve(w http.ResponseWriter, r *http.Request) (userID int64, sid string, ok bool, fresh string, err error) {
	v := c.read(r, c.Name)
	if v == "" {
		return 0, "", false, "", nil
	}
	uid, s, issued, alive, ierr := c.check(r.Context(), v)
	if ierr != nil {
		return 0, "", false, "", ierr
	}
	if alive && time.Since(issued) < c.rotateAfter() {
		return uid, s, true, "", nil
	}
	fresh, uid, s, ok, rerr := c.rotate(w, r, v)
	if rerr != nil {
		return 0, "", false, "", rerr
	}
	return uid, s, ok, fresh, nil
}

// Resolve identifies the request's user, rotating the cookie when it is older
// than AccessTokenDuration. ok is false when nobody is signed in; err is set
// only for a lookup failure.
func (c *CookieSessions) Resolve(w http.ResponseWriter, r *http.Request) (userID int64, sid string, ok bool, err error) {
	userID, sid, ok, _, err = c.resolve(w, r)
	return userID, sid, ok, err
}

// End revokes the request's session and clears the cookie.
func (c *CookieSessions) End(w http.ResponseWriter, r *http.Request) {
	uid, sid := c.SIDFrom(r)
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
