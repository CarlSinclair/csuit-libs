package account

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/emailchange"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/twofa"
	"github.com/CarlSinclair/csuit-libs/validate"
)

const tgLinkTTL = 15 * time.Minute

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logger.Error("account: write JSON response failed: %v", err)
	}
}

type accountHandler func(w http.ResponseWriter, r *http.Request, cur *Current, a row)

func (k *Kit) guard(h accountHandler) http.HandlerFunc {
	return k.sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		cur, err := k.Current(w, r)
		if err != nil {
			logger.Error("%s auth: session lookup for %s: %v", k.cfg.Name, r.URL.Path, err)
			http.Error(w, "unavailable", http.StatusInternalServerError)
			return
		}
		if cur == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if r.Method == http.MethodPost {
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
		}
		a, err := k.row(cur.ID)
		if err != nil {
			logger.Error("%s auth: account row for %s: %v", k.cfg.Name, r.URL.Path, err)
			http.Error(w, "unavailable", http.StatusInternalServerError)
			return
		}
		h(w, r, cur, a)
	})
}

func (k *Kit) back(w http.ResponseWriter, r *http.Request, kind, key string) {
	if k.cfg.Flash != nil {
		k.cfg.Flash(w, kind, key)
	}
	http.Redirect(w, r, "/account", http.StatusSeeOther)
}

func (k *Kit) panel(w http.ResponseWriter, r *http.Request, status int, lang, name string, data any) {
	var buf bytes.Buffer
	if err := k.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		logger.Error("%s auth: render %s: %v", k.cfg.Name, name, err)
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store, private")
	k.cfg.Panel(w, r, status, lang, template.HTML(buf.String()))
}

func (k *Kit) loginPassword(w http.ResponseWriter, r *http.Request) {
	fail := func(key string) {
		http.Redirect(w, r, "/login?e="+key, http.StatusSeeOther)
	}
	if err := r.ParseForm(); err != nil {
		fail("bad_request")
		return
	}
	ip := k.ip(r)
	email := normalizeEmail(r.FormValue("email"))
	if k.cfg.Captcha != nil && !k.cfg.Captcha(r, strings.TrimSpace(r.FormValue("captcha_id"))) {
		logger.Warn("%s auth: sign-in without a solved captcha loc=%s", k.cfg.Name, logger.LocationFromRequest(r))
		fail("captcha")
		return
	}
	if !k.limits.Allow("login-ip:"+ip, 20, time.Minute) || !k.limits.Allow("login-email:"+email, 8, 10*time.Minute) {
		logger.Warn("%s auth: password login rate limit loc=%s", k.cfg.Name, logger.LocationFromRequest(r))
		fail("too_many")
		return
	}
	if r.FormValue("action") == "magic" {
		verify := k.cfg.MagicVerify
		if verify == "" {
			verify = "/login/verify"
		}
		switch err := k.MagicRequest(r, email, verify); {
		case err == nil:
			http.Redirect(w, r, "/login?e=link_sent", http.StatusSeeOther)
		case errors.Is(err, ErrMagicEmail):
			fail("invalid_email")
		default:
			logger.Error("%s auth: sign-in link request loc=%s: %v", k.cfg.Name, logger.LocationFromRequest(r), err)
			fail("mail_failed")
		}
		return
	}
	var a row
	var found bool
	var err error
	if k.cfg.Handles && !strings.Contains(email, "@") {
		a, found, err = k.rowByHandle(email)
	} else {
		a, found, err = k.rowByEmail(email)
	}
	if err != nil {
		logger.Error("%s auth: password login lookup: %v", k.cfg.Name, err)
		fail("system_error")
		return
	}
	ok := false
	if found {
		ok = checkPassword(a.Hash, r.FormValue("password"))
	} else {
		validate.BurnPasswordCheck(r.FormValue("password"))
	}
	if !found || !ok || !a.Active {
		logger.Warn("%s auth: password login failed loc=%s known=%v", k.cfg.Name, logger.LocationFromRequest(r), found)
		fail("invalid_login")
		return
	}
	dest, err := k.SignIn(w, r, Subject{ID: a.ID, Email: a.Email}, twofa.ViaPassword)
	if err != nil {
		logger.Error("%s auth: password login for %d: %v", k.cfg.Name, a.ID, err)
		fail("system_error")
		return
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func (k *Kit) savePassword(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	if !k.confirmAction(r, a, true) {
		k.back(w, r, "error", "auth_failed")
		return
	}
	pw := r.FormValue("new_password")
	if pw != r.FormValue("new_password2") {
		k.back(w, r, "error", "password_mismatch")
		return
	}
	hash, err := hashPassword(pw)
	if err != nil {
		if errors.Is(err, errWeakPassword) {
			k.back(w, r, "error", "password_weak")
			return
		}
		logger.Error("%s auth: hash password for %d: %v", k.cfg.Name, a.ID, err)
		k.back(w, r, "error", "system_error")
		return
	}
	if err := k.setPassword(a.ID, hash); err != nil {
		logger.Error("%v", err)
		k.back(w, r, "error", "system_error")
		return
	}
	if err := k.sessions.RevokeAll(r.Context(), a.ID, cur.SID); err != nil {
		logger.Error("%s auth: revoke other sessions after password change for %d: %v", k.cfg.Name, a.ID, err)
		k.back(w, r, "error", "password_saved_sessions_failed")
		return
	}
	k.audit(r, a.ID, "password_changed")
	k.back(w, r, "success", "password_saved")
}

func (k *Kit) totpBegin(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	if a.TOTPOn {
		k.back(w, r, "error", "bad_request")
		return
	}
	secret, err := twofa.NewSecret(k.cfg.Name, a.Email)
	if err != nil {
		logger.Error("%s auth: generate TOTP secret for %d: %v", k.cfg.Name, a.ID, err)
		k.back(w, r, "error", "system_error")
		return
	}
	if err := k.setTOTP(a.ID, secret, false); err != nil {
		logger.Error("%v", err)
		k.back(w, r, "error", "system_error")
		return
	}
	http.Redirect(w, r, "/account#modal-totp-setup", http.StatusSeeOther)
}

func (k *Kit) totpEnable(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	if !a.TOTPSetup() {
		k.back(w, r, "error", "bad_request")
		return
	}
	if !k.limits.Allow(fmt.Sprintf("totpenable:%d", a.ID), 8, 10*time.Minute) {
		k.back(w, r, "error", "too_many")
		return
	}
	step, ok := twofa.VerifyStep(a.TOTPSecret, strings.TrimSpace(r.FormValue("code")), time.Now())
	if !ok {
		logger.Warn("%s auth: wrong TOTP enrolment code user=%d loc=%s", k.cfg.Name, a.ID, logger.LocationFromRequest(r))
		k.back(w, r, "error", "invalid_code")
		return
	}
	if err := k.setTOTP(a.ID, a.TOTPSecret, true); err != nil {
		logger.Error("%v", err)
		k.back(w, r, "error", "system_error")
		return
	}
	if !k.flow.ClaimTOTPStep(a.ID, step) {
		logger.Warn("%s auth: enrolment TOTP step could not be recorded user=%d", k.cfg.Name, a.ID)
	}
	codes, err := k.replaceRecoveryCodes(a.ID)
	if err != nil {
		logger.Error("%v", err)
		k.back(w, r, "error", "recovery_failed")
		return
	}
	k.audit(r, a.ID, "totp_enabled")
	k.showCodes(w, r, a, codes)
}

func (k *Kit) showCodes(w http.ResponseWriter, r *http.Request, a row, codes []string) {
	lang := k.lang(r, a.ID, a.Lang)
	k.panel(w, r, http.StatusOK, lang, "acct_recovery", map[string]any{"Lang": lang, "Codes": codes})
}

func (k *Kit) totpDisable(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	if !a.TOTPOn || !k.confirmAction(r, a, false) {
		k.back(w, r, "error", "auth_failed")
		return
	}
	if err := k.setTOTP(a.ID, "", false); err != nil {
		logger.Error("%v", err)
		k.back(w, r, "error", "system_error")
		return
	}
	if err := k.clearRecoveryCodes(a.ID); err != nil {
		logger.Error("%v", err)
		k.back(w, r, "error", "recovery_failed")
		return
	}
	k.audit(r, a.ID, "totp_disabled")
	k.back(w, r, "success", "totp_disabled")
}

func (k *Kit) recoveryRegenerate(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	if !a.TOTPOn || !k.confirmAction(r, a, false) {
		k.back(w, r, "error", "auth_failed")
		return
	}
	codes, err := k.replaceRecoveryCodes(a.ID)
	if err != nil {
		logger.Error("%v", err)
		k.back(w, r, "error", "recovery_failed")
		return
	}
	k.audit(r, a.ID, "recovery_codes_regenerated")
	k.showCodes(w, r, a, codes)
}

func (k *Kit) savePrefs(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	if !k.confirmAction(r, a, false) {
		k.back(w, r, "error", "auth_failed")
		return
	}
	require := r.FormValue("require") == "1"
	if require {
		if _, enabled := k.methodsFor(a, r); !hasOther(enabled) {
			k.back(w, r, "error", "require_needs_method")
			return
		}
	}
	p := twofa.Prefs{Require: &require, All: r.FormValue("mode") == "all"}
	if err := k.prefs.Save(a.ID, p); err != nil {
		logger.Error("%s auth: save 2FA preferences for %d: %v", k.cfg.Name, a.ID, err)
		k.back(w, r, "error", "prefs_failed")
		return
	}
	k.audit(r, a.ID, "twofa_prefs "+p.Encode())
	k.back(w, r, "success", "prefs_saved")
}

func hasOther(enabled []twofa.Method) bool {
	for _, m := range enabled {
		if m != twofa.MethodEmail {
			return true
		}
	}
	return false
}

func (k *Kit) telegramLink(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	bot := k.tg.Bot()
	if bot == nil {
		k.back(w, r, "error", "telegram_off")
		return
	}
	if !k.limits.Allow(fmt.Sprintf("tglink:%d", a.ID), 6, 10*time.Minute) {
		k.back(w, r, "error", "too_many")
		return
	}
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		logger.Error("%s auth: Telegram link token for %d: %v", k.cfg.Name, a.ID, err)
		k.back(w, r, "error", "system_error")
		return
	}
	token := k.linkPrefix() + hex.EncodeToString(raw)
	if err := k.storeToken(token, a.ID, purposeLink, tgLinkTTL); err != nil {
		logger.Error("%v", err)
		k.back(w, r, "error", "system_error")
		return
	}
	lang := k.lang(r, a.ID, a.Lang)
	k.panel(w, r, http.StatusOK, lang, "acct_tglink", map[string]any{
		"Lang": lang,
		"URL":  "https://t.me/" + url.PathEscape(bot.Username) + "?start=" + url.QueryEscape(token),
	})
}

func (k *Kit) telegramUnlink(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	if !k.confirmAction(r, a, false) {
		k.back(w, r, "error", "auth_failed")
		return
	}
	if err := k.setTelegramChat(a.ID, 0); err != nil {
		logger.Error("%v", err)
		k.back(w, r, "error", "system_error")
		return
	}
	k.audit(r, a.ID, "telegram_unlinked")
	k.back(w, r, "success", "telegram_unlinked")
}

func (k *Kit) revokeOthers(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	if err := k.sessions.RevokeAll(r.Context(), a.ID, cur.SID); err != nil {
		logger.Error("%s auth: revoke other sessions for %d: %v", k.cfg.Name, a.ID, err)
		k.back(w, r, "error", "session_revoke_failed")
		return
	}
	k.back(w, r, "success", "sessions_revoked")
}

func (k *Kit) emailStore() *emailchange.SQLStore {
	return &emailchange.SQLStore{DB: k.db, TextTime: true}
}

func (k *Kit) emailChange(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	if !k.confirmAction(r, a, true) {
		k.back(w, r, "error", "auth_failed")
		return
	}
	base := ""
	if k.cfg.BaseURL != nil {
		base = k.cfg.BaseURL()
	}
	if base == "" || k.cfg.Mail == nil {
		logger.Error("%s auth: email change for %d cannot send its link: base URL or mailer missing", k.cfg.Name, a.ID)
		k.back(w, r, "error", "email_change_failed")
		return
	}
	next := normalizeEmail(r.FormValue("email"))
	lang := k.lang(r, a.ID, a.Lang)
	_, err := emailchange.Start(r.Context(), k.emailStore(), a.ID, a.Email, next, emailchange.Options{}, base, "/account/email/confirm", func(to, link string) error {
		return k.cfg.Mail(to, k.t(lang, "acct.mail_email_subject"), k.t(lang, "acct.mail_email_title"), k.t(lang, "acct.mail_email_body"), link, k.t(lang, "acct.mail_email_button"))
	})
	switch {
	case errors.Is(err, emailchange.ErrInvalidEmail), errors.Is(err, emailchange.ErrSameEmail):
		k.back(w, r, "error", "email_invalid")
		return
	case errors.Is(err, emailchange.ErrTaken):
		k.back(w, r, "error", "email_taken")
		return
	case err != nil:
		logger.Error("%s auth: email change for %d to %s failed: %v", k.cfg.Name, a.ID, next, err)
		k.back(w, r, "error", "email_change_failed")
		return
	}
	k.audit(r, a.ID, "email_change_requested")
	k.back(w, r, "success", "email_change_sent")
}

func (k *Kit) emailConfirm(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
	old := a.Email
	p, err := emailchange.Confirm(r.Context(), k.emailStore(), r.URL.Query().Get("token"), a.ID, emailchange.Options{})
	if err != nil {
		switch {
		case errors.Is(err, emailchange.ErrNotFound), errors.Is(err, emailchange.ErrExpired), errors.Is(err, emailchange.ErrSession):
			k.back(w, r, "error", "email_link_invalid")
		case errors.Is(err, emailchange.ErrTaken):
			logger.Warn("%s auth: email change for %d refused: address now belongs to another account", k.cfg.Name, a.ID)
			k.back(w, r, "error", "email_taken")
		default:
			logger.Error("%s auth: email change confirm for %d: %v", k.cfg.Name, a.ID, err)
			k.back(w, r, "error", "system_error")
		}
		return
	}
	k.audit(r, a.ID, "email_changed")
	if k.cfg.Mail != nil {
		lang := k.lang(r, a.ID, a.Lang)
		if err := k.cfg.Mail(old, k.t(lang, "acct.mail_changed_subject"), k.t(lang, "acct.mail_changed_title"), k.t(lang, "acct.mail_changed_body", "Email", p.NewEmail), "", ""); err != nil {
			logger.Error("%s auth: %d changed email but the notice to the previous address %s failed: %v", k.cfg.Name, a.ID, old, err)
		}
	}
	k.back(w, r, "success", "email_changed")
}

func (k *Kit) emailLink(w http.ResponseWriter, r *http.Request) {
	twofa.LinkHost{Page: func(w http.ResponseWriter, r *http.Request, state, token string) {
		lang := k.lang(r, 0, "")
		k.panel(w, r, http.StatusOK, lang, "acct_link", map[string]any{"Lang": lang, "State": state, "Token": token})
	}}.ServeHTTP(w, r)
}

var loginErrors = map[string]bool{"invalid_login": true, "too_many": true, "system_error": true, "bad_request": true, "session_expired": true, "sso_failed": true, "sso_denied": true, "sso_email": true, "captcha": true, "invalid_email": true, "mail_failed": true}

func LoginError(r *http.Request) string {
	e := r.URL.Query().Get("e")
	if !loginErrors[e] {
		return ""
	}
	return "acct.flash." + e
}

// LoginSent reports whether the sign-in page was reached after a sign-in link
// was requested; the page shows the "acct.flash.link_sent" notice then.
func LoginSent(r *http.Request) bool { return r.URL.Query().Get("e") == "link_sent" }

func (k *Kit) VerifyPassword(id int64, pw string) bool {
	a, err := k.row(id)
	if err != nil {
		logger.Error("%v", err)
		return false
	}
	return checkPassword(a.Hash, pw)
}

func (k *Kit) AccountFlags(id int64) (hasPassword, needsCode bool, err error) {
	a, err := k.row(id)
	if err != nil {
		return false, false, err
	}
	return a.Hash != "", a.TOTPOn, nil
}

func (k *Kit) Confirm(r *http.Request, id int64) error {
	a, err := k.row(id)
	if err != nil {
		return err
	}
	if !k.confirmAction(r, a, true) {
		return errConfirmFailed
	}
	return nil
}

var errConfirmFailed = errors.New("second factor not confirmed")

func IsConfirmFailed(err error) bool { return errors.Is(err, errConfirmFailed) }
