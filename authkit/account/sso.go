package account

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/CarlSinclair/csuit-libs/accountkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/ssokit"
)

var ErrSSONeedsEmail = errors.New("account: this service needs an email on the single sign-on account")

var ErrSSODenied = errors.New("account: the single sign-on account has no access to this service")

// SSO connects the kit to the central account: sign-in, the link started from
// the account's own page, and the calls CSuit makes itself (keep the address in
// step, sign out, export, delete).
type SSO struct {
	Client *ssokit.Client
	// Create registers a new local account. r is nil when CSuit prepares the
	// account ahead of the sign-in; a product that needs the person's own
	// request returns ssokit.ErrUnsupported then and is asked again with it.
	Create func(r *http.Request, email, lang string) (int64, error)
	// Data deletes and exports an account.
	Data *accountkit.Kit
	// SharedBot says this service sends with the bot of the central account, so a
	// chat linked there is good here too. Another bot cannot write to it.
	SharedBot bool

	adapter *ssokit.Adapter
}

func (k *Kit) MountSSO(mux *http.ServeMux, s SSO) {
	k.sso = &s
	s.adapter = k.ssoAdapter(s)
	mux.Handle("POST "+ssokit.ProvisionPath, s.adapter.ProvisionHandler())
	mux.Handle("POST "+ssokit.ExportPath, s.adapter.ExportHandler())
	mux.Handle("GET "+ssokit.LinkPath, s.adapter.LinkStart())
	mux.HandleFunc("GET /sso/start", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Client.Start(w, r, "/"); err != nil {
			logger.Error("%s sso start: %v", k.cfg.Name, err)
			http.Redirect(w, r, "/login?e=sso_failed", http.StatusSeeOther)
		}
	})
	mux.HandleFunc("GET /sso/callback", func(w http.ResponseWriter, r *http.Request) {
		res, err := s.Client.Finish(w, r)
		if err != nil {
			logger.Warn("%s sso callback refused: %v", k.cfg.Name, err)
			http.Redirect(w, r, "/login?e=sso_failed", http.StatusSeeOther)
			return
		}
		sub, err := k.LinkSSO(res.Claims, func(email, lang string) (int64, error) { return s.Create(r, email, lang) })
		if err != nil {
			code := "sso_failed"
			if errors.Is(err, ErrSSODenied) {
				code = "sso_denied"
			}
			if errors.Is(err, ErrSSONeedsEmail) {
				code = "sso_email"
			}
			logger.Warn("%s sso resolve email=%q: %v", k.cfg.Name, res.Claims.Email, err)
			http.Redirect(w, r, "/login?e="+code, http.StatusSeeOther)
			return
		}
		if err := k.Issue(w, r, sub); err != nil {
			logger.Error("%s sso session for %d: %v", k.cfg.Name, sub.ID, err)
			http.Redirect(w, r, "/login?e=sso_failed", http.StatusSeeOther)
			return
		}
		if k.cfg.Audit != nil {
			k.cfg.Audit(r, sub.ID, "sso sign-in")
		}
		http.Redirect(w, r, k.dest(w, r, sub.ID), http.StatusSeeOther)
	})
}

func (k *Kit) SSOReady() bool { return k.sso != nil }

// WrapSSO finishes a link started on the central account's page once the
// person is signed in here. It returns next unchanged without single sign-on.
func (k *Kit) WrapSSO(next http.Handler) http.Handler {
	if k.sso == nil {
		return next
	}
	return k.sso.adapter.Wrap(next)
}

func (k *Kit) ssoAdapter(s SSO) *ssokit.Adapter {
	a := &ssokit.Adapter{
		Name:      k.cfg.Prefix,
		LoginPath: "/login",
		Settings:  func(*http.Request) (ssokit.Settings, bool) { return s.Client.Settings(), true },
		Find:      func(ctx context.Context, id int64) (*ssokit.Account, error) { return k.ssoFind(ctx, "id=?", id) },
		FindByEmail: func(ctx context.Context, email string) (*ssokit.Account, error) {
			return k.ssoFind(ctx, "email=?", email)
		},
		Match: func(ctx context.Context, p ssokit.Profile) (*ssokit.Account, error) {
			c := ssokit.Claims{Email: p.Email, EmailVerified: p.EmailVerified, Lang: p.Lang}
			c.RegisteredClaims.Subject = p.Sub
			sub, err := k.LinkSSO(c, func(email, lang string) (int64, error) { return s.Create(nil, email, lang) })
			if errors.Is(err, ErrSSONeedsEmail) || errors.Is(err, ErrSSODenied) {
				return nil, ssokit.ErrUnsupported
			}
			if err != nil {
				return nil, err
			}
			return &ssokit.Account{ID: sub.ID, Email: sub.Email}, nil
		},
		Sync: func(ctx context.Context, a *ssokit.Account, p ssokit.Profile) error {
			if _, err := k.db.ExecContext(ctx, `UPDATE users SET sso_sub='' WHERE sso_sub=? AND id<>?`, p.Sub, a.ID); err != nil {
				return fmt.Errorf("release sub=%s: %w", p.Sub, err)
			}
			_, err := k.db.ExecContext(ctx, `UPDATE users SET sso_sub=? WHERE id=?`, p.Sub, a.ID)
			return err
		},
		SetEmail: func(ctx context.Context, id int64, email string) error {
			_, err := k.db.ExecContext(ctx, `UPDATE users SET email=? WHERE id=?`, email, id)
			return err
		},
		// A disabled or deleted central account loses its sessions and its hold
		// on the local one. Enabling it again restores the hold through Sync.
		Deactivate: func(ctx context.Context, id int64) error {
			if err := k.RevokeAll(ctx, id, ""); err != nil {
				return err
			}
			_, err := k.db.ExecContext(ctx, `UPDATE users SET sso_sub='' WHERE id=?`, id)
			return err
		},
		Erase: func(ctx context.Context, id int64) error {
			a, err := k.ssoFind(ctx, "id=?", id)
			if err != nil || a == nil {
				return err
			}
			if err := s.Data.Erase(ctx, id); err != nil {
				return err
			}
			k.audit(nil, id, "account_deleted")
			return nil
		},
		Export: s.Data.ExportData,
		Session: func(_ http.ResponseWriter, r *http.Request) int64 {
			cur, err := k.Current(nil, r)
			if err != nil {
				logger.Error("%s sso link: session lookup: %v", k.cfg.Name, err)
				return 0
			}
			if cur == nil {
				return 0
			}
			return cur.ID
		},
	}
	if s.SharedBot {
		a.SetTelegram = func(_ context.Context, id, chat int64) error { return k.setTelegramChat(id, chat) }
	}
	return a
}

func (k *Kit) ssoFind(ctx context.Context, where string, arg any) (*ssokit.Account, error) {
	var a ssokit.Account
	err := k.db.QueryRowContext(ctx, `SELECT id, email FROM users WHERE `+where, arg).Scan(&a.ID, &a.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// ssoSubject refuses an account that is switched off here.
func (k *Kit) ssoSubject(id int64) (Subject, error) {
	s, ok, err := k.cfg.Load(id)
	if err != nil {
		return Subject{}, fmt.Errorf("%s sso load account=%d: %w", k.cfg.Name, id, err)
	}
	if !ok {
		return Subject{}, fmt.Errorf("%s sso: account=%d is not active: %w", k.cfg.Name, id, ErrSSODenied)
	}
	return s, nil
}

func (k *Kit) LinkSSO(c ssokit.Claims, create func(email, lang string) (int64, error)) (Subject, error) {
	var id int64
	err := k.db.QueryRow(`SELECT id FROM users WHERE sso_sub=?`, c.Subject()).Scan(&id)
	if err == nil {
		return k.ssoSubject(id)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Subject{}, fmt.Errorf("%s sso lookup sub=%s: %w", k.cfg.Name, c.Subject(), err)
	}
	mail := normalizeEmail(c.Email)
	if mail == "" {
		return Subject{}, ErrSSONeedsEmail
	}
	var linked string
	err = k.db.QueryRow(`SELECT id, sso_sub FROM users WHERE email=?`, mail).Scan(&id, &linked)
	switch {
	case err == nil:
		if linked != "" && linked != c.Subject() {
			return Subject{}, fmt.Errorf("%s sso: email %q is already linked to another single sign-on account: %w", k.cfg.Name, mail, ErrSSODenied)
		}
	case errors.Is(err, sql.ErrNoRows):
		if id, err = create(mail, c.Lang); err != nil {
			return Subject{}, fmt.Errorf("%s sso create account email=%q: %w", k.cfg.Name, mail, err)
		}
	default:
		return Subject{}, fmt.Errorf("%s sso lookup email=%q: %w", k.cfg.Name, mail, err)
	}
	if _, err := k.db.Exec(`UPDATE users SET sso_sub=?, verified_at=CASE WHEN verified_at='' THEN ? ELSE verified_at END WHERE id=?`, c.Subject(), time.Now().UTC().Format("2006-01-02T15:04:05Z"), id); err != nil {
		return Subject{}, fmt.Errorf("%s sso link account=%d sub=%s: %w", k.cfg.Name, id, c.Subject(), err)
	}
	return k.ssoSubject(id)
}
