package account

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/emailchange"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/twofa"
	"github.com/CarlSinclair/csuit-libs/validate"
)

// Refusal is why an account action was not carried out. Key is the suffix of
// its "acct.flash." text. Cause is set when the reason is a failure on our
// side, not something the person can correct.
type Refusal struct {
	Key   string
	Cause error
}

func (e *Refusal) Error() string {
	if e.Cause != nil {
		return e.Key + ": " + e.Cause.Error()
	}
	return e.Key
}

func (e *Refusal) Unwrap() error { return e.Cause }

func refuse(key string) error              { return &Refusal{Key: key} }
func failed(key string, cause error) error { return &Refusal{Key: key, Cause: cause} }

// AsRefusal returns the refusal in err. Any other error reads as system_error.
func AsRefusal(err error) *Refusal {
	var ref *Refusal
	if errors.As(err, &ref) {
		return ref
	}
	return &Refusal{Key: "system_error", Cause: err}
}

// refusalKey logs a failure on our side and returns the text key to show.
func (k *Kit) refusalKey(err error) string {
	ref := AsRefusal(err)
	if ref.Cause != nil {
		logger.Error("%s auth: %v", k.cfg.Name, ref)
	}
	return ref.Key
}

func (k *Kit) allowLogin(r *http.Request, email string) bool {
	if k.limits.Allow("login-ip:"+k.ip(r), 20, time.Minute) && k.limits.Allow("login-email:"+email, 8, 10*time.Minute) {
		return true
	}
	logger.Warn("%s auth: password login rate limit loc=%s", k.cfg.Name, logger.LocationFromRequest(r))
	return false
}

func (k *Kit) passwordSubject(r *http.Request, email, password string) (Subject, error) {
	var a row
	var found bool
	var err error
	if k.cfg.Handles && !strings.Contains(email, "@") {
		a, found, err = k.rowByHandle(email)
	} else {
		a, found, err = k.rowByEmail(email)
	}
	if err != nil {
		return Subject{}, failed("system_error", fmt.Errorf("password login lookup: %w", err))
	}
	ok := false
	if found {
		ok = checkPassword(a.Hash, password)
	} else {
		validate.BurnPasswordCheck(password)
	}
	if !found || !ok || !a.Active {
		logger.Warn("%s auth: password login failed loc=%s known=%v", k.cfg.Name, logger.LocationFromRequest(r), found)
		return Subject{}, refuse("invalid_login")
	}
	return Subject{ID: a.ID, Email: a.Email}, nil
}

func (k *Kit) changePassword(r *http.Request, a row, pw, keepSID string) error {
	hash, err := hashPassword(pw)
	if errors.Is(err, errWeakPassword) {
		return refuse("password_weak")
	}
	if err != nil {
		return failed("system_error", fmt.Errorf("hash password for %d: %w", a.ID, err))
	}
	if err := k.setPassword(a.ID, hash); err != nil {
		return failed("system_error", err)
	}
	k.audit(r, a.ID, "password_changed")
	if err := k.sessions.RevokeAll(r.Context(), a.ID, keepSID); err != nil {
		return failed("password_saved_sessions_failed", fmt.Errorf("revoke other sessions after password change for %d: %w", a.ID, err))
	}
	return nil
}

func (k *Kit) beginTOTP(a row) (string, error) {
	if a.TOTPOn {
		return "", refuse("bad_request")
	}
	secret, err := twofa.NewSecret(k.cfg.Name, a.Email)
	if err != nil {
		return "", failed("system_error", fmt.Errorf("generate TOTP secret for %d: %w", a.ID, err))
	}
	if err := k.setTOTP(a.ID, secret, false); err != nil {
		return "", failed("system_error", err)
	}
	return secret, nil
}

// enableTOTP turns the authenticator on once its first code is right. proven is
// asked after that, so a mistyped code does not use the proof up.
func (k *Kit) enableTOTP(r *http.Request, a row, code string, proven func() bool) ([]string, error) {
	if !a.TOTPSetup() {
		return nil, refuse("bad_request")
	}
	if !k.limits.Allow(fmt.Sprintf("totpenable:%d", a.ID), 8, 10*time.Minute) {
		return nil, refuse("too_many")
	}
	step, ok := twofa.VerifyStep(a.TOTPSecret, strings.TrimSpace(code), time.Now())
	if !ok {
		logger.Warn("%s auth: wrong TOTP enrolment code user=%d loc=%s", k.cfg.Name, a.ID, logger.LocationFromRequest(r))
		return nil, refuse("invalid_code")
	}
	if !proven() {
		return nil, refuse("auth_failed")
	}
	if err := k.setTOTP(a.ID, a.TOTPSecret, true); err != nil {
		return nil, failed("system_error", err)
	}
	if !k.flow.ClaimTOTPStep(a.ID, step) {
		logger.Warn("%s auth: enrolment TOTP step could not be recorded user=%d", k.cfg.Name, a.ID)
	}
	k.audit(r, a.ID, "totp_enabled")
	codes, err := k.replaceRecoveryCodes(a.ID)
	if err != nil {
		return nil, failed("recovery_failed", err)
	}
	return codes, nil
}

func (k *Kit) disableTOTP(r *http.Request, a row) error {
	if err := k.setTOTP(a.ID, "", false); err != nil {
		return failed("system_error", err)
	}
	k.audit(r, a.ID, "totp_disabled")
	if err := k.clearRecoveryCodes(a.ID); err != nil {
		return failed("recovery_failed", err)
	}
	return nil
}

func (k *Kit) newRecoveryCodes(r *http.Request, a row) ([]string, error) {
	codes, err := k.replaceRecoveryCodes(a.ID)
	if err != nil {
		return nil, failed("recovery_failed", err)
	}
	k.audit(r, a.ID, "recovery_codes_regenerated")
	return codes, nil
}

func (k *Kit) startEmailChange(r *http.Request, a row, rawNext string) error {
	base := ""
	if k.cfg.BaseURL != nil {
		base = k.cfg.BaseURL()
	}
	if base == "" || k.cfg.Mail == nil {
		return failed("email_change_failed", fmt.Errorf("email change for %d cannot send its link: %w", a.ID, ErrMagicUnavailable))
	}
	next := normalizeEmail(rawNext)
	lang := k.lang(r, a.ID, a.Lang)
	_, err := emailchange.Start(r.Context(), k.emailStore(), a.ID, a.Email, next, emailchange.Options{}, base, "/account/email/confirm", func(to, link string) error {
		return k.cfg.Mail(to, k.t(lang, "acct.mail_email_subject"), k.t(lang, "acct.mail_email_title"), k.t(lang, "acct.mail_email_body"), link, k.t(lang, "acct.mail_email_button"))
	})
	switch {
	case errors.Is(err, emailchange.ErrInvalidEmail), errors.Is(err, emailchange.ErrSameEmail):
		return refuse("email_invalid")
	case errors.Is(err, emailchange.ErrTaken):
		return refuse("email_taken")
	case err != nil:
		return failed("email_change_failed", fmt.Errorf("email change for %d to %s: %w", a.ID, next, err))
	}
	return nil
}
