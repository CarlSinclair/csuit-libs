package acctauth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/authkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/passkeys"
	"github.com/CarlSinclair/csuit-libs/session"
	"github.com/CarlSinclair/csuit-libs/sessionstore"
	"github.com/CarlSinclair/csuit-libs/telegram"
	"github.com/CarlSinclair/csuit-libs/twofa"
	"github.com/CarlSinclair/csuit-libs/uikit"
	"github.com/golang-jwt/jwt/v5"
	_ "modernc.org/sqlite"
)

const mfaTTL = 5 * time.Minute

type Subject struct {
	ID    int64
	Email string
}

type Config struct {
	Name           string
	Prefix         string
	DB             *sql.DB
	Home           string
	Load           func(id int64) (Subject, bool, error)
	ClientIP       func(r *http.Request) string
	Audit          func(r *http.Request, id int64, action string)
	Flash          func(w http.ResponseWriter, kind, key string)
	T              func(lang, key string, kv ...any) string
	Panel          func(w http.ResponseWriter, r *http.Request, status int, lang string, body template.HTML)
	Mail           func(to, subject, title, body, link, button string) error
	BaseURL        func() string
	Lang           func(r *http.Request, id int64) string
	Handles        bool
	TelegramSignup func(chat int64) (int64, error)
}

type Kit struct {
	cfg       Config
	db        *sql.DB
	secret    string
	flow      *authkit.Service
	sessions  *session.Manager
	refresher *session.Refresher
	pk        *passkeys.Service
	pkh       *passkeys.Handlers
	prefs     twofa.SQLPrefs
	limits    limiter
	step      twofa.StepHost[*Subject]
	confirm   twofa.ConfirmHost[*Subject]
	tg        *Telegram
	tgFlow    *telegram.LoginFlow
	tgHTTP    telegram.LoginHTTPConfig
	tmpl      *template.Template
	sso       *SSO
}

type Current struct {
	Subject
	SID string
}

func New(cfg Config) (*Kit, error) {
	if cfg.DB == nil {
		return nil, fmt.Errorf("%s auth: no database", cfg.Name)
	}
	db := cfg.DB
	var err error
	k := &Kit{cfg: cfg, db: db}
	if k.secret, err = k.loadSecret(); err != nil {
		return nil, err
	}
	dbf := func() *sql.DB { return k.db }
	store := &sessionstore.Store{DB: dbf}
	k.sessions = &session.Manager{Store: store, CacheTTL: authkit.AccessTokenDuration}
	k.refresher = &session.Refresher{Store: store, Sessions: k.sessions}
	k.prefs = twofa.SQLPrefs{DB: dbf, SQLite: true}
	k.flow = &authkit.Service{
		DB:                  dbf,
		Secret:              func() string { return k.secret },
		Sessions:            k.sessions,
		RecoveryCodeColumn:  "code",
		RecoveryCodeUsedAt:  true,
		RedisConfigured:     sessionstore.RedisConfigured,
		ErrRedisUnavailable: sessionstore.ErrRedisNotConfigured,
	}
	k.pk = &passkeys.Service{
		DB:          dbf,
		DisplayName: cfg.Name,
		Dialect:     passkeys.SQLite,
		Revoke:      func(ctx context.Context, userID int64, sid string) error { return k.sessions.Revoke(ctx, userID, sid) },
	}
	k.pkh = k.passkeyHandlers()
	k.tg = TG
	k.tg.attach(k)
	k.initTelegram()
	k.initHosts()
	k.tmpl, err = template.New("acctauth").Funcs(uikit.FuncMap()).Funcs(template.FuncMap{"t": k.t}).Parse(Templates)
	if err != nil {
		return nil, fmt.Errorf("%s auth templates: %w", cfg.Name, err)
	}
	return k, nil
}

func (k *Kit) loadSecret() (string, error) {
	var v string
	err := k.db.QueryRow(`SELECT value FROM settings WHERE key='jwt_secret'`).Scan(&v)
	if err == nil && authkit.CheckSecret(v) == nil {
		return v, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%s auth secret: %w", k.cfg.Name, err)
	}
	b := make([]byte, 48)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("%s auth secret: %w", k.cfg.Name, err)
	}
	v = hex.EncodeToString(b)
	if _, err := k.db.Exec(`INSERT INTO settings(key, value) VALUES('jwt_secret', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, v); err != nil {
		return "", fmt.Errorf("%s auth secret store: %w", k.cfg.Name, err)
	}
	return v, nil
}

func (k *Kit) cookie(name string) string { return k.cfg.Prefix + "_" + name }

func (k *Kit) setCookie(w http.ResponseWriter, name, value string, ttl time.Duration) {
	c := &http.Cookie{Name: k.cookie(name), Value: value, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
	if ttl > 0 {
		c.Expires = time.Now().Add(ttl)
		c.MaxAge = int(ttl.Seconds())
	} else {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (k *Kit) clearCookies(w http.ResponseWriter) {
	for _, n := range []string{"access", "refresh", "mfa"} {
		k.setCookie(w, n, "", 0)
	}
}

func (k *Kit) CSRF(sid string) string {
	m := hmac.New(sha256.New, []byte(k.secret))
	m.Write([]byte("csrf:" + sid))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func (k *Kit) Issue(w http.ResponseWriter, r *http.Request, s Subject) error {
	pair, err := k.flow.GenerateTokenPair(s.ID)
	if err != nil {
		return fmt.Errorf("%s token pair for %d: %w", k.cfg.Name, s.ID, err)
	}
	k.pk.TagSession(pair.RefreshToken, "", r.UserAgent())
	k.setCookie(w, "access", pair.AccessToken, authkit.AccessTokenDuration)
	k.setCookie(w, "refresh", pair.RefreshToken, authkit.RefreshTokenDuration)
	k.setCookie(w, "mfa", "", 0)
	k.audit(r, s.ID, "login_ok")
	return nil
}

func (k *Kit) audit(r *http.Request, id int64, action string) {
	if k.cfg.Audit != nil {
		k.cfg.Audit(r, id, action)
	}
}

func (k *Kit) ip(r *http.Request) string {
	if k.cfg.ClientIP != nil {
		return k.cfg.ClientIP(r)
	}
	return r.RemoteAddr
}

func (k *Kit) SignIn(w http.ResponseWriter, r *http.Request, s Subject, via twofa.Via) (string, error) {
	prefs, enabled := k.methods(s.ID, r)
	if via != twofa.ViaPasskey && prefs.NeedsStep(via, enabled) {
		temp, err := k.flow.GenerateTemp2FAToken(s.ID)
		if err != nil {
			return "", fmt.Errorf("%s 2FA token for %d: %w", k.cfg.Name, s.ID, err)
		}
		first := twofa.Method("")
		switch via {
		case twofa.ViaMagic:
			first = twofa.MethodEmail
		case twofa.ViaTelegram:
			first = twofa.MethodTelegram
		}
		if first != "" {
			if err := twofa.MarkFirst(temp, first); err != nil {
				return "", fmt.Errorf("%s 2FA credit for %d: %w", k.cfg.Name, s.ID, err)
			}
		}
		k.setCookie(w, "mfa", temp, mfaTTL)
		return "/auth/2fa", nil
	}
	if err := k.Issue(w, r, s); err != nil {
		return "", err
	}
	return k.cfg.Home, nil
}

func (k *Kit) Current(w http.ResponseWriter, r *http.Request) (*Current, error) {
	if c, err := r.Cookie(k.cookie("access")); err == nil && c.Value != "" {
		acc, verr := k.flow.VerifyAccess(r.Context(), c.Value)
		if verr == nil {
			s, ok, lerr := k.cfg.Load(acc.UserID)
			if lerr != nil {
				return nil, lerr
			}
			if ok {
				return &Current{Subject: s, SID: acc.SID}, nil
			}
			logger.Warn("%s auth: access token for missing account %d", k.cfg.Name, acc.UserID)
		} else if errors.Is(verr, authkit.ErrAccessUnavailable) {
			return nil, verr
		}
	}
	if w == nil {
		return nil, nil
	}
	return k.refresh(w, r)
}

func (k *Kit) refresh(w http.ResponseWriter, r *http.Request) (*Current, error) {
	rc, err := r.Cookie(k.cookie("refresh"))
	if err != nil || rc.Value == "" {
		return nil, nil
	}
	parsed, perr := jwt.ParseWithClaims(rc.Value, jwt.MapClaims{}, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(k.secret), nil
	})
	if perr != nil || !parsed.Valid {
		k.clearCookies(w)
		logger.Warn("%s auth: refresh token rejected loc=%s err=%v", k.cfg.Name, logger.LocationFromRequest(r), perr)
		return nil, nil
	}
	if claims, ok := parsed.Claims.(jwt.MapClaims); !ok || claims["scope"] != "refresh" {
		k.clearCookies(w)
		logger.Warn("%s auth: refresh cookie with wrong scope loc=%s", k.cfg.Name, logger.LocationFromRequest(r))
		return nil, nil
	}
	device := authkit.DeviceTag(r.UserAgent())
	out, rerr := k.refresher.Refresh(r.Context(), authkit.HashToken(rc.Value),
		func() bool { d := authkit.RefreshTokenDevice(parsed); return d != "" && d == device },
		func(uid int64, sid string) (session.Minted, error) { return k.flow.MintRefresh(uid, sid, device) })
	switch {
	case errors.Is(rerr, session.ErrRefreshInvalid), errors.Is(rerr, session.ErrRefreshReused):
		k.clearCookies(w)
		logger.Warn("%s auth: refresh token refused loc=%s err=%v", k.cfg.Name, logger.LocationFromRequest(r), rerr)
		return nil, nil
	case rerr != nil:
		return nil, fmt.Errorf("%s refresh session: %w", k.cfg.Name, rerr)
	}
	s, ok, err := k.cfg.Load(out.UserID)
	if err != nil {
		return nil, err
	}
	if !ok {
		k.clearCookies(w)
		return nil, nil
	}
	access, err := k.flow.GenerateAccessToken(out.UserID, out.SID)
	if err != nil {
		return nil, fmt.Errorf("%s access token for %d: %w", k.cfg.Name, out.UserID, err)
	}
	k.setCookie(w, "access", access, authkit.AccessTokenDuration)
	if out.NewToken != "" {
		k.setCookie(w, "refresh", out.NewToken, authkit.RefreshTokenDuration)
	}
	k.sessions.Touch(r.Context(), out.UserID, out.SID)
	return &Current{Subject: s, SID: out.SID}, nil
}

func (k *Kit) currentSID(r *http.Request) string {
	c, err := r.Cookie(k.cookie("refresh"))
	if err != nil || c.Value == "" {
		return ""
	}
	var sid string
	if err := k.db.QueryRow(`SELECT sid FROM refresh_tokens WHERE token_hash=?`, authkit.HashToken(c.Value)).Scan(&sid); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logger.Error("%s auth: current session lookup: %v", k.cfg.Name, err)
		}
		return ""
	}
	return sid
}

func (k *Kit) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(k.cookie("refresh")); err == nil && c.Value != "" {
		hash := authkit.HashToken(c.Value)
		var uid int64
		var sid string
		qerr := k.db.QueryRow(`SELECT user_id, sid FROM refresh_tokens WHERE token_hash=?`, hash).Scan(&uid, &sid)
		switch {
		case qerr == nil && sid != "":
			if rerr := k.sessions.Revoke(r.Context(), uid, sid); rerr != nil {
				logger.Error("%s auth: logout revoke session %s of %d: %v", k.cfg.Name, sid, uid, rerr)
			}
		case qerr != nil && !errors.Is(qerr, sql.ErrNoRows):
			logger.Error("%s auth: logout lookup: %v", k.cfg.Name, qerr)
		}
		if _, err := k.db.Exec(`DELETE FROM refresh_tokens WHERE token_hash=?`, hash); err != nil {
			logger.Error("%s auth: logout delete refresh token: %v", k.cfg.Name, err)
		}
	}
	k.clearCookies(w)
}

func (k *Kit) RevokeAll(ctx context.Context, id int64, keepSID string) error {
	return k.sessions.RevokeAll(ctx, id, keepSID)
}

func (k *Kit) RevokeOthers(r *http.Request, id int64) error {
	return k.sessions.RevokeAll(r.Context(), id, k.currentSID(r))
}

func (k *Kit) Purge(id int64) error {
	if err := k.sessions.RevokeAll(context.Background(), id, ""); err != nil {
		return fmt.Errorf("%s auth purge sessions %d: %w", k.cfg.Name, id, err)
	}
	return nil
}

func (k *Kit) Housekeeping() {
	if _, err := k.db.Exec(`DELETE FROM refresh_tokens WHERE expires_at < ?`, time.Now().UTC().Add(-24*time.Hour)); err != nil {
		logger.Error("%s auth: purge expired refresh tokens: %v", k.cfg.Name, err)
	}
	if _, err := k.db.Exec(`DELETE FROM login_tokens WHERE expires_at < ?`, time.Now().Add(-24*time.Hour).Unix()); err != nil {
		logger.Error("%s auth: purge expired login tokens: %v", k.cfg.Name, err)
	}
}

func hostOf(r *http.Request) string { return passkeys.HostOf(r) }

func (k *Kit) sameOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Sec-Fetch-Site") {
		case "same-origin", "none":
			next(w, r)
			return
		case "":
			if o := r.Header.Get("Origin"); o == "" || strings.TrimPrefix(strings.TrimPrefix(o, "https://"), "http://") == r.Host {
				next(w, r)
				return
			}
		}
		logger.Warn("%s auth: cross-site %s %s refused loc=%s", k.cfg.Name, r.Method, r.URL.Path, logger.LocationFromRequest(r))
		http.Error(w, "forbidden", http.StatusForbidden)
	}
}

func (k *Kit) ClearCookies(w http.ResponseWriter) { k.clearCookies(w) }

func FileBeside(db *sql.DB, name string) (string, error) {
	rows, err := db.Query(`PRAGMA database_list`)
	if err != nil {
		return "", fmt.Errorf("locate database directory: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var seq int
		var n, file string
		if err := rows.Scan(&seq, &n, &file); err != nil {
			return "", fmt.Errorf("locate database directory: %w", err)
		}
		if n == "main" && file != "" {
			return filepath.Join(filepath.Dir(file), name), nil
		}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("locate database directory: %w", err)
	}
	return "", nil
}

func (k *Kit) TelegramReady() bool { return k.tg.Ready() }
