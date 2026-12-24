package ssokit

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	StartPath      = "/login/sso"
	CallbackPath   = "/login/sso/callback"
	KeyFailed      = "login.sso.failed"
	KeyNoUser      = "login.sso.no_user"
	StatusDisabled = "disabled"
	StatusDeleted  = "deleted"
)

type Settings struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	BaseURL      string
}

type Account struct {
	ID       int64
	Email    string
	Name     string
	Lang     string
	Role     string
	Telegram int64
	Disabled bool
}

type Adapter struct {
	Name        string
	Prefix      string
	Home        string
	LoginPath   string
	Settings    func(r *http.Request) (Settings, bool)
	Fail        func(w http.ResponseWriter, r *http.Request, key string)
	ClientIP    func(r *http.Request) string
	Find        func(ctx context.Context, id int64) (*Account, error)
	FindByEmail func(ctx context.Context, email string) (*Account, error)
	// Match picks, or creates, the local user of an account CSuit has no user
	// id for yet. Without it FindByEmail decides and nobody is created. It
	// returns ErrUnsupported when the sign-in itself has to settle it.
	Match       func(ctx context.Context, p Profile) (*Account, error)
	Allowed     func(a *Account) bool
	Login       func(w http.ResponseWriter, r *http.Request, a *Account, returnTo string) error
	Sync        func(ctx context.Context, a *Account, p Profile) error
	SetEmail    func(ctx context.Context, id int64, email string) error
	SetTelegram func(ctx context.Context, id int64, chat int64) error
	Deactivate  func(ctx context.Context, id int64) error
	Erase       func(ctx context.Context, id int64) error
	Export      func(ctx context.Context, id int64) (map[string]any, error)
	Session     func(w http.ResponseWriter, r *http.Request) int64

	mu      sync.Mutex
	clients map[string]*Client
}

func (a *Adapter) StartRoute() string    { return a.Prefix + StartPath }
func (a *Adapter) CallbackRoute() string { return a.Prefix + CallbackPath }

func (a *Adapter) Mount(reg func(method, path string, h http.Handler)) {
	reg(http.MethodGet, a.StartRoute(), http.HandlerFunc(a.Start))
	reg(http.MethodGet, a.CallbackRoute(), http.HandlerFunc(a.Callback))
	reg(http.MethodPost, ProvisionPath, a.ProvisionHandler())
	reg(http.MethodPost, ExportPath, a.ExportHandler())
	reg(http.MethodGet, LinkPath, a.LinkStart())
}

func (a *Adapter) client(r *http.Request) *Client {
	s, ok := a.Settings(r)
	if !ok || s.Issuer == "" || s.ClientID == "" || s.ClientSecret == "" {
		return nil
	}
	base := strings.TrimRight(s.BaseURL, "/")
	if base == "" {
		if r.Host == "" {
			return nil
		}
		base = "https://" + strings.ToLower(r.Host)
	}
	key := base + "|" + s.Issuer + "|" + s.ClientID + "|" + s.ClientSecret
	a.mu.Lock()
	defer a.mu.Unlock()
	if c, ok := a.clients[key]; ok {
		return c
	}
	sum := sha256.Sum256([]byte(a.Name + "-sso:" + s.ClientSecret))
	cli, err := New(Config{Issuer: s.Issuer, ClientID: s.ClientID, ClientSecret: s.ClientSecret, RedirectURL: base + a.CallbackRoute(), CookieKey: sum[:], CookieName: a.Name + "_sso"})
	if err != nil {
		logger.Error("%s: sso client is misconfigured: %v", a.Name, err)
		return nil
	}
	if a.clients == nil {
		a.clients = map[string]*Client{}
	}
	a.clients[key] = cli
	return cli
}

func (a *Adapter) ip(r *http.Request) string {
	if a.ClientIP != nil {
		return a.ClientIP(r)
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (a *Adapter) Ready(r *http.Request) bool { return a.client(r) != nil }

func (a *Adapter) Start(w http.ResponseWriter, r *http.Request) {
	cli := a.client(r)
	if cli == nil {
		a.Fail(w, r, KeyFailed)
		return
	}
	home := a.Home
	if home == "" {
		home = "/"
	}
	if err := cli.Start(w, r, home); err != nil {
		logger.Error("%s: sso start: %v", a.Name, err)
		a.Fail(w, r, KeyFailed)
	}
}

func (a *Adapter) Callback(w http.ResponseWriter, r *http.Request) {
	cli := a.client(r)
	if cli == nil {
		a.Fail(w, r, KeyFailed)
		return
	}
	res, err := cli.Finish(w, r)
	if err != nil {
		logger.Warn("%s: sso callback refused loc=%s: %v", a.Name, logger.LocationFromRequest(r), err)
		a.Fail(w, r, KeyFailed)
		return
	}
	id, perr := strconv.ParseInt(res.Claims.UID, 10, 64)
	if res.Claims.UID == "" || perr != nil || id <= 0 {
		logger.Warn("%s: sso account %s came without a local user id", a.Name, res.Claims.Subject())
		a.Fail(w, r, KeyNoUser)
		return
	}
	acc, err := a.Find(r.Context(), id)
	if err != nil {
		logger.Error("%s: sso user lookup uid=%d account=%s: %v", a.Name, id, res.Claims.Subject(), err)
		a.Fail(w, r, KeyFailed)
		return
	}
	if acc == nil {
		logger.Warn("%s: sso login refused, user %d no longer exists (account %s)", a.Name, id, res.Claims.Subject())
		a.Fail(w, r, KeyNoUser)
		return
	}
	if acc.Disabled || (a.Allowed != nil && !a.Allowed(acc)) {
		logger.Warn("%s: sso login refused uid=%d role=%s (account %s)", a.Name, acc.ID, acc.Role, res.Claims.Subject())
		a.Fail(w, r, KeyNoUser)
		return
	}
	if err := a.Login(w, r, acc, res.ReturnTo); err != nil {
		logger.Error("%s: sso session uid=%d account=%s: %v", a.Name, acc.ID, res.Claims.Subject(), err)
		a.Fail(w, r, KeyFailed)
		return
	}
	logger.Info("%s: sso login uid=%d account=%s", a.Name, acc.ID, res.Claims.Subject())
}

func (a *Adapter) verify(r *http.Request, raw string) (Claims, error) {
	cli := a.client(r)
	if cli == nil {
		return Claims{}, fmt.Errorf("sso is not configured")
	}
	return cli.Verify(r.Context(), raw, "")
}

func (a *Adapter) ProvisionHandler() http.Handler {
	return ProvisionHandler(a.verify, a.provision, a.hooks())
}

func (a *Adapter) ExportHandler() http.Handler {
	return ExportHandler(a.verify, a.hooks())
}

func (a *Adapter) hooks() Hooks {
	h := Hooks{}
	if a.Erase != nil {
		h.Erase = func(ctx context.Context, uid string) error {
			id, err := strconv.ParseInt(uid, 10, 64)
			if err != nil {
				return fmt.Errorf("bad uid %q", uid)
			}
			if err := a.Erase(ctx, id); err != nil {
				logger.Error("%s: sso erase uid=%d: %v", a.Name, id, err)
				return err
			}
			return nil
		}
	}
	if a.Export != nil {
		h.Export = func(ctx context.Context, uid string) (map[string]any, error) {
			id, err := strconv.ParseInt(uid, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("bad uid %q", uid)
			}
			out, err := a.Export(ctx, id)
			if err != nil {
				logger.Error("%s: sso export uid=%d: %v", a.Name, id, err)
			}
			return out, err
		}
	}
	return h
}

func (a *Adapter) provision(ctx context.Context, p Profile) (string, error) {
	var acc *Account
	var err error
	if p.UID != "" {
		id, perr := strconv.ParseInt(p.UID, 10, 64)
		if perr != nil {
			return "", ErrGone{UID: p.UID}
		}
		if acc, err = a.Find(ctx, id); err != nil {
			logger.Error("%s: sso provision lookup uid=%s account=%s: %v", a.Name, p.UID, p.Sub, err)
			return "", err
		}
		if acc == nil {
			return "", ErrGone{UID: p.UID}
		}
	} else if a.Match != nil {
		if acc, err = a.Match(ctx, p); err != nil {
			if !errors.Is(err, ErrUnsupported) {
				logger.Error("%s: sso provision match account=%s: %v", a.Name, p.Sub, err)
			}
			return "", err
		}
	} else {
		email := strings.ToLower(strings.TrimSpace(p.Email))
		if email == "" {
			logger.Warn("%s: sso provision refused, account %s has no verified email and no linked user", a.Name, p.Sub)
			return "", fmt.Errorf("no verified email to match")
		}
		if acc, err = a.FindByEmail(ctx, email); err != nil {
			logger.Error("%s: sso provision lookup %q account=%s: %v", a.Name, email, p.Sub, err)
			return "", err
		}
		if acc == nil {
			logger.Warn("%s: sso provision refused, no user for %q (account %s)", a.Name, email, p.Sub)
			return "", fmt.Errorf("no local user")
		}
	}
	if a.Allowed != nil && !a.Allowed(acc) {
		logger.Warn("%s: sso provision refused uid=%d role=%s (account %s)", a.Name, acc.ID, acc.Role, p.Sub)
		return "", fmt.Errorf("role %s cannot use single sign-on", acc.Role)
	}
	uid := strconv.FormatInt(acc.ID, 10)
	if p.Status == StatusDisabled || p.Status == StatusDeleted {
		if a.Deactivate == nil {
			logger.Warn("%s: sso account %s is %s, user=%d keeps its data and sessions", a.Name, p.Sub, p.Status, acc.ID)
			return uid, nil
		}
		if err := a.Deactivate(ctx, acc.ID); err != nil {
			logger.Error("%s: sso deactivate user=%d account=%s: %v", a.Name, acc.ID, p.Sub, err)
			return "", fmt.Errorf("deactivate user=%d: %w", acc.ID, err)
		}
		return uid, nil
	}
	if a.Sync != nil {
		if err := a.Sync(ctx, acc, p); err != nil {
			logger.Error("%s: sso sync user=%d account=%s: %v", a.Name, acc.ID, p.Sub, err)
			return "", fmt.Errorf("sync user=%d: %w", acc.ID, err)
		}
	}
	if email := strings.ToLower(strings.TrimSpace(p.Email)); email != "" && a.SetEmail != nil && !strings.EqualFold(email, acc.Email) {
		other, oerr := a.FindByEmail(ctx, email)
		switch {
		case oerr != nil:
			logger.Error("%s: sso email check %q user=%d: %v", a.Name, email, acc.ID, oerr)
			return "", oerr
		case other != nil && other.ID != acc.ID:
			logger.Warn("%s: sso email of user=%d not updated, %q belongs to user=%d", a.Name, acc.ID, email, other.ID)
		default:
			if err := a.SetEmail(ctx, acc.ID, email); err != nil {
				logger.Error("%s: sso email user=%d: %v", a.Name, acc.ID, err)
				return "", fmt.Errorf("update email user=%d: %w", acc.ID, err)
			}
		}
	}
	if p.TelegramID > 0 && a.SetTelegram != nil && p.TelegramID != acc.Telegram {
		if err := a.SetTelegram(ctx, acc.ID, p.TelegramID); err != nil {
			logger.Error("%s: sso telegram user=%d: %v", a.Name, acc.ID, err)
			return "", fmt.Errorf("update telegram user=%d: %w", acc.ID, err)
		}
	}
	return uid, nil
}

func (a *Adapter) linkConfig(r *http.Request) (string, string, string, bool) {
	s, ok := a.Settings(r)
	if !ok || a.client(r) == nil {
		return "", "", "", false
	}
	return s.Issuer, s.ClientID, s.ClientSecret, true
}

func (a *Adapter) LinkStart() http.HandlerFunc { return LinkStart(a.linkConfig, a.LoginPath) }

func (a *Adapter) Wrap(next http.Handler) http.Handler {
	return LinkMiddleware(next, a.linkConfig, func(w http.ResponseWriter, r *http.Request) string {
		if id := a.Session(w, r); id > 0 {
			return strconv.FormatInt(id, 10)
		}
		return ""
	})
}
