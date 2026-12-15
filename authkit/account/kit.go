package account

import (
	"context"
	"crypto/rand"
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
	"github.com/CarlSinclair/csuit-libs/limiter"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/notifykit"
	"github.com/CarlSinclair/csuit-libs/passkeys"
	"github.com/CarlSinclair/csuit-libs/session"
	"github.com/CarlSinclair/csuit-libs/sessionstore"
	"github.com/CarlSinclair/csuit-libs/telegram"
	"github.com/CarlSinclair/csuit-libs/twofa"
	"github.com/CarlSinclair/csuit-libs/uikit"
	_ "modernc.org/sqlite"
)

const mfaTTL = 5 * time.Minute

type Subject struct {
	ID    int64
	Email string
}

type Config struct {
	Name           string
	Prefix         string // the app name: it is the session cookie, and prefixes the short-lived <Prefix>_mfa and <Prefix>_next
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
	NotifyPrefs    notifykit.PrefStore
	Captcha        func(r *http.Request, id string) bool
	MagicVerify    string
	SealTOTP       func(id int64, plain string) (string, error)
	OpenTOTP       func(id int64, stored string) (string, error)
	HomeFor        func(id int64) string
	AfterIssue     func(w http.ResponseWriter, r *http.Request, s Subject)
	MySQL          bool
	Secret         string
}

type Kit struct {
	cfg       Config
	db        *sql.DB
	secret    string
	flow      *authkit.Service
	cs        *authkit.CookieSessions
	sessions  *session.Manager
	refresher *session.Refresher
	pk        *passkeys.Service
	pkh       *passkeys.Handlers
	prefs     twofa.SQLPrefs
	limits    limiter.Window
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
	k.cs = &authkit.CookieSessions{
		Secret: k.secret,
		DB:     dbf,
		Name:   k.cfg.Prefix,
		TTL:    func() time.Duration { return authkit.RefreshTokenDuration },
		Tag:    cfg.Name,
		Stay:   true,
	}
	if err := k.cs.Init(); err != nil {
		return nil, fmt.Errorf("%s auth sessions: %w", cfg.Name, err)
	}
	k.sessions = k.cs.Mgr
	k.refresher = k.cs.Ref
	k.prefs = twofa.SQLPrefs{DB: dbf, SQLite: !cfg.MySQL}
	k.flow = k.cs.Kit
	k.flow.RecoveryCodeColumn = "code"
	k.flow.RecoveryCodeUsedAt = true
	k.flow.RedisConfigured = sessionstore.RedisConfigured
	k.flow.ErrRedisUnavailable = sessionstore.ErrRedisNotConfigured
	k.pk = &passkeys.Service{
		DB:          dbf,
		DisplayName: cfg.Name,
		Dialect:     k.passkeyDialect(),
		Revoke:      func(ctx context.Context, userID int64, sid string) error { return k.sessions.Revoke(ctx, userID, sid) },
	}
	k.pkh = k.passkeyHandlers()
	k.tg = TG
	k.tg.attach(k)
	k.initTelegram()
	k.initHosts()
	k.tmpl, err = template.New("account").Funcs(uikit.FuncMap()).Funcs(template.FuncMap{"t": k.t}).Parse(Templates)
	if err != nil {
		return nil, fmt.Errorf("%s auth templates: %w", cfg.Name, err)
	}
	return k, nil
}

func (k *Kit) home(id int64) string {
	if k.cfg.HomeFor != nil {
		if h := k.cfg.HomeFor(id); h != "" {
			return h
		}
	}
	return k.cfg.Home
}

func (k *Kit) ReturnAfterLogin(w http.ResponseWriter, path string) {
	if path == "" || path[0] != '/' || strings.HasPrefix(path, "//") || strings.HasPrefix(path, "/\\") || strings.ContainsAny(path, "\r\n") {
		return
	}
	k.setCookie(w, "next", path, 15*time.Minute)
}

func (k *Kit) dest(w http.ResponseWriter, r *http.Request, id int64) string {
	c, err := r.Cookie(k.cookie("next"))
	if err != nil || c.Value == "" {
		return k.home(id)
	}
	k.setCookie(w, "next", "", 0)
	p := c.Value
	if p[0] != '/' || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") || strings.ContainsAny(p, "\r\n") {
		return k.home(id)
	}
	return p
}

func (k *Kit) passkeyDialect() passkeys.Dialect {
	if k.cfg.MySQL {
		return passkeys.MySQL
	}
	return passkeys.SQLite
}

func (k *Kit) loadSecret() (string, error) {
	if k.cfg.Secret != "" {
		if err := authkit.CheckSecret(k.cfg.Secret); err != nil {
			return "", fmt.Errorf("%s auth secret: %w", k.cfg.Name, err)
		}
		return k.cfg.Secret, nil
	}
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
	http.SetCookie(w, &http.Cookie{Name: k.cfg.Prefix, Value: "", Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	k.setCookie(w, "mfa", "", 0)
}

func (k *Kit) StaySelect(r *http.Request, lang string) template.HTML {
	return authkit.StaySelect(r, func(key string) string { return k.t(lang, key) })
}

func (k *Kit) SignKey(purpose string) string { return authkit.SignPayload(k.secret, purpose) }

func (k *Kit) SIDFrom(r *http.Request) string {
	_, sid := k.cs.SIDFrom(r)
	return sid
}

func (k *Kit) Issue(w http.ResponseWriter, r *http.Request, s Subject) error {
	if _, err := k.cs.Start(w, r, s.ID, logger.LocationFromRequest(r)); err != nil {
		return fmt.Errorf("%s session for %d: %w", k.cfg.Name, s.ID, err)
	}
	k.setCookie(w, "mfa", "", 0)
	k.audit(r, s.ID, "login_ok")
	if k.cfg.AfterIssue != nil {
		k.cfg.AfterIssue(w, r, s)
	}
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
	return k.dest(w, r, s.ID), nil
}

func (k *Kit) Current(w http.ResponseWriter, r *http.Request) (*Current, error) {
	var uid int64
	var sid string
	var ok bool
	var err error
	if w == nil {
		uid, sid, ok, err = k.cs.Current(r)
	} else {
		uid, sid, ok, err = k.cs.Resolve(w, r)
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	s, found, lerr := k.cfg.Load(uid)
	if lerr != nil {
		return nil, lerr
	}
	if !found {
		logger.Warn("%s auth: session for missing account %d", k.cfg.Name, uid)
		return nil, nil
	}
	return &Current{Subject: s, SID: sid}, nil
}

func (k *Kit) Logout(w http.ResponseWriter, r *http.Request) {
	k.cs.End(w, r)
	k.setCookie(w, "mfa", "", 0)
}

func (k *Kit) RevokeAll(ctx context.Context, id int64, keepSID string) error {
	return k.sessions.RevokeAll(ctx, id, keepSID)
}

func (k *Kit) RevokeOthers(r *http.Request, id int64) error {
	_, sid := k.cs.SIDFrom(r)
	_, err := k.cs.Others(r.Context(), id, sid)
	return err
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
