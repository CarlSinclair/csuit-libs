package acctauth

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/authkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/mailer"
)

const (
	purposeMagic = "magic"
	magicTTL     = 15 * time.Minute
)

var (
	ErrMagicRate        = errors.New("too many sign-in requests")
	ErrMagicUnavailable = errors.New("mail or base URL is not configured")
	ErrMagicEmail       = errors.New("invalid email address")
)

// MagicRequest emails a one-time sign-in link to an existing active account.
// An unknown or inactive address is logged and reported as success so the
// response never reveals which accounts exist. verifyPath is the host's route
// that receives ?token= and calls MagicConsume.
func (k *Kit) MagicRequest(r *http.Request, rawEmail, verifyPath string) error {
	email, err := mailer.ValidateAddress(rawEmail)
	if err != nil {
		return ErrMagicEmail
	}
	email = normalizeEmail(email)
	ip := k.ip(r)
	if !k.limits.allow("magic-ip:"+ip, 10, 15*time.Minute) || !k.limits.allow("magic-email:"+email, 3, 15*time.Minute) {
		logger.Warn("%s auth: magic link rate limited ip=%s email=%s", k.cfg.Name, ip, email)
		return ErrMagicRate
	}
	a, found, err := k.rowByEmail(email)
	if err != nil {
		return err
	}
	if !found || !a.Active {
		logger.Warn("%s auth: magic link requested for unknown or inactive account %s ip=%s", k.cfg.Name, email, ip)
		return nil
	}
	return k.MagicSend(r, a.ID, verifyPath)
}

// MintMagic stores a one-time sign-in token for an account and returns it.
// Hosts without a running kit (CLI recovery links) call it directly.
func MintMagic(db *sql.DB, name string, id int64) (string, error) {
	token, _, err := authkit.NewMagicToken(magicTTL)
	if err != nil {
		return "", fmt.Errorf("%s magic token for %d: %w", name, id, err)
	}
	if _, err := db.Exec(`INSERT INTO login_tokens(token_hash,user_id,purpose,expires_at) VALUES(?,?,?,?)`,
		authkit.HashToken(token), id, purposeMagic, time.Now().Add(magicTTL).Unix()); err != nil {
		return "", fmt.Errorf("%s store magic token for %d: %w", name, id, err)
	}
	return token, nil
}

// MagicSend mints a sign-in link for an existing account and emails it. Used
// by MagicRequest and by hosts that invite a user.
func (k *Kit) MagicSend(r *http.Request, id int64, verifyPath string) error {
	a, err := k.row(id)
	if err != nil {
		return err
	}
	base := ""
	if k.cfg.BaseURL != nil {
		base = k.cfg.BaseURL()
	}
	if base == "" || k.cfg.Mail == nil {
		return ErrMagicUnavailable
	}
	token, err := MintMagic(k.db, k.cfg.Name, a.ID)
	if err != nil {
		return err
	}
	lang := k.lang(r, a.ID, a.Lang)
	link := strings.TrimRight(base, "/") + verifyPath + "?token=" + url.QueryEscape(token)
	if err := k.cfg.Mail(a.Email, k.t(lang, "acct.mail_magic_subject"), k.t(lang, "acct.mail_magic_title"), k.t(lang, "acct.mail_magic_body"), link, k.t(lang, "acct.mail_magic_button")); err != nil {
		return fmt.Errorf("%s send magic link to %d: %w", k.cfg.Name, a.ID, err)
	}
	return nil
}

// MagicConsume spends a sign-in link token. ok is false for an unknown, used,
// expired or inactive-account token; the host then passes the Subject to
// SignIn with twofa.ViaMagic.
func (k *Kit) MagicConsume(token string) (Subject, bool, error) {
	id, ok, err := k.consumeToken(token, purposeMagic)
	if err != nil || !ok {
		return Subject{}, false, err
	}
	a, err := k.row(id)
	if err != nil {
		return Subject{}, false, err
	}
	if !a.Active {
		logger.Warn("%s auth: magic link for inactive account %d", k.cfg.Name, id)
		return Subject{}, false, nil
	}
	return Subject{ID: a.ID, Email: a.Email}, true, nil
}
