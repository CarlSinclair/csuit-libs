package account

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/ssokit"
)

var ErrSSONeedsEmail = errors.New("account: this service needs an email on the single sign-on account")

var ErrSSODenied = errors.New("account: the single sign-on account has no access to this service")

type SSO struct {
	Client  *ssokit.Client
	Resolve func(r *http.Request, c ssokit.Claims) (Subject, error)
}

func (k *Kit) MountSSO(mux *http.ServeMux, s SSO) {
	k.sso = &s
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
		sub, err := s.Resolve(r, res.Claims)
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

func (k *Kit) LinkSSO(c ssokit.Claims, create func(email, lang string) (int64, error)) (Subject, error) {
	var id int64
	var email string
	err := k.db.QueryRow(`SELECT id, email FROM users WHERE sso_sub=?`, c.Subject()).Scan(&id, &email)
	if err == nil {
		return Subject{ID: id, Email: email}, nil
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
	return Subject{ID: id, Email: mail}, nil
}
