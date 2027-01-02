package account

import (
	"context"
	"errors"
	"fmt"
	"github.com/CarlSinclair/csuit-libs/csrfkit"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/passkeys"
	"github.com/CarlSinclair/csuit-libs/twofa"
)

var totpCodeRe = regexp.MustCompile(`^[0-9]{6}$`)

func (k *Kit) lang(r *http.Request, id int64, stored string) string {
	if stored != "" {
		return stored
	}
	if k.cfg.Lang != nil {
		return k.cfg.Lang(r, id)
	}
	return "en"
}

func (k *Kit) t(lang, key string, kv ...any) string {
	if k.cfg.T == nil {
		return key
	}
	return k.cfg.T(lang, key, kv...)
}

func (k *Kit) telegramLinked(a row) bool { return a.TG > 0 && k.tg.Ready() }

func (k *Kit) methodsFor(a row, r *http.Request) (twofa.Prefs, []twofa.Method) {
	p, enabled, err := k.lookupMethods(a, r)
	if err != nil {
		logger.Error("%s auth: passkey lookup for %d: %v", k.cfg.Name, a.ID, err)
	}
	return p, enabled
}

// lookupMethods is methodsFor for a proof, where a failed passkey lookup must
// stop the action: without the passkey, email would pass for the best method.
func (k *Kit) lookupMethods(a row, r *http.Request) (twofa.Prefs, []twofa.Method, error) {
	p := k.prefs.Get(a.ID)
	enabled := p.Enabled(a.TOTPOn, k.telegramLinked(a))
	has, err := k.pk.HasUsable(a.ID, hostOf(r))
	if has {
		enabled = append(enabled, twofa.MethodPasskey)
	}
	if a.Email == "" {
		kept := enabled[:0:0]
		for _, m := range enabled {
			if m != twofa.MethodEmail {
				kept = append(kept, m)
			}
		}
		enabled = kept
	}
	return p, enabled, err
}

func (k *Kit) methods(id int64, r *http.Request) (twofa.Prefs, []twofa.Method) {
	a, err := k.row(id)
	if err != nil {
		logger.Error("%s auth: methods for %d: %v", k.cfg.Name, id, err)
		return k.prefs.Get(id), twofa.Prefs{}.Enabled(false, false)
	}
	return k.methodsFor(a, r)
}

func (k *Kit) totpProof(a row, code string) bool {
	code = strings.TrimSpace(code)
	if code == "" {
		return false
	}
	if totpCodeRe.MatchString(code) {
		if !a.TOTPOn {
			return false
		}
		step, ok := twofa.VerifyStep(a.TOTPSecret, code, time.Now())
		return ok && k.flow.ClaimTOTPStep(a.ID, step)
	}
	return k.flow.VerifyAndConsumeRecoveryCode(a.ID, strings.ToUpper(code))
}

// confirmResult is the outcome of the check before a protected action.
type confirmResult int

const (
	confirmOK confirmResult = iota
	confirmLimited
	confirmBadPassword
	confirmNoProof
	confirmBroken
)

func (k *Kit) confirmAction(r *http.Request, a row, skipPassword bool) bool {
	return k.checkConfirmation(r, a, skipPassword) == confirmOK
}

// confirmConnect is confirmAction for connecting another sign-in method. It
// passes when the account has no method besides email.
func (k *Kit) confirmConnect(r *http.Request, a row) bool {
	_, enabled, err := k.lookupMethods(a, r)
	if err != nil {
		logger.Error("%s auth: passkey lookup before connecting a method user=%d: %v", k.cfg.Name, a.ID, err)
		return false
	}
	return !twofa.HasFactor(enabled) || k.confirmAction(r, a, true)
}

func (k *Kit) checkConfirmation(r *http.Request, a row, skipPassword bool) confirmResult {
	if !k.limits.Allow(fmt.Sprintf("confirm:%d", a.ID), 8, 10*time.Minute) {
		logger.Warn("%s auth: confirmation rate limit user=%d loc=%s", k.cfg.Name, a.ID, logger.LocationFromRequest(r))
		return confirmLimited
	}
	if !skipPassword && a.Hash != "" && !checkPassword(a.Hash, r.FormValue("password")) {
		logger.Warn("%s auth: wrong password on a protected action user=%d loc=%s", k.cfg.Name, a.ID, logger.LocationFromRequest(r))
		return confirmBadPassword
	}
	prefs, enabled, err := k.lookupMethods(a, r)
	if err != nil {
		logger.Error("%s auth: passkey lookup for the proof of user=%d: %v", k.cfg.Name, a.ID, err)
		return confirmBroken
	}
	ok, err := prefs.ProofSatisfied(k.cfg.Prefix, a.ID, enabled, k.totpProof(a, r.FormValue("totp_code")))
	if err != nil {
		logger.Error("%s auth: second-factor proof check failed user=%d: %v", k.cfg.Name, a.ID, err)
		return confirmBroken
	}
	if !ok {
		logger.Warn("%s auth: second factor missing on a protected action user=%d loc=%s", k.cfg.Name, a.ID, logger.LocationFromRequest(r))
		return confirmNoProof
	}
	return confirmOK
}

func (k *Kit) sendEmailLink(r *http.Request, a row) (token, secret string, err error) {
	base := ""
	if k.cfg.BaseURL != nil {
		base = k.cfg.BaseURL()
	}
	if base == "" || k.cfg.Mail == nil {
		return "", "", errors.New("mail or base URL is not configured")
	}
	token, secret, err = twofa.StartEmailApproval(k.cfg.Prefix, a.ID)
	if err != nil {
		return "", "", err
	}
	lang := k.lang(r, a.ID, a.Lang)
	link := strings.TrimRight(base, "/") + "/auth/2fa/email/link?t=" + token
	if err := k.cfg.Mail(a.Email, k.t(lang, "tfa_mail_subject"), k.t(lang, "tfa_mail_title"), k.t(lang, "tfa_mail_body")+"\n\n"+k.t(lang, "tfa_mail_disclaimer"), link, k.t(lang, "tfa_mail_button")); err != nil {
		twofa.DiscardEmailApproval(k.cfg.Prefix, a.ID, token)
		return "", "", fmt.Errorf("send 2FA approval link to %d: %w", a.ID, err)
	}
	return token, secret, nil
}

func (k *Kit) startTelegramApproval(r *http.Request, a row) (string, string, error) {
	bot := k.tg.Bot()
	if bot == nil {
		return "", "", errors.New("telegram bot is not configured")
	}
	if a.TG <= 0 {
		return "", "", errors.New("no Telegram chat linked")
	}
	lang := k.lang(r, a.ID, a.Lang)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	return twofa.StartApproval(ctx, bot, k.tenantDir(), a.ID, a.TG, twofa.Texts{
		Prompt:  k.t(lang, "acct.tg_approve_prompt"),
		Approve: k.t(lang, "acct.tg_approve_btn"),
		Deny:    k.t(lang, "acct.tg_deny_btn"),
	})
}

func jsonWrite(w http.ResponseWriter, status int, v any) {
	writeJSON(w, status, v)
}

func (k *Kit) initHosts() {
	fail := func(w http.ResponseWriter, r *http.Request, status int, key string) {
		writeJSON(w, status, map[string]any{"error": key})
	}
	k.step = &twofa.SignIn[*Subject]{
		Cookie:   k.cookie("mfa"),
		NewToken: k.flow.GenerateTemp2FAToken,
		Parse:    k.flow.ValidateTemp2FAToken,
		Load: func(id int64) (*Subject, error) {
			s, ok, err := k.cfg.Load(id)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, fmt.Errorf("%s account %d does not exist or is not active", k.cfg.Name, id)
			}
			return &s, nil
		},
		ID:      func(s *Subject) int64 { return s.ID },
		Methods: func(r *http.Request, s *Subject) (twofa.Prefs, []twofa.Method) { return k.methods(s.ID, r) },
		PasswordHash: func(s *Subject) string {
			a, err := k.row(s.ID)
			if err != nil {
				logger.Error("%s auth: 2fa step account %d: %v", k.cfg.Name, s.ID, err)
				return ""
			}
			return a.Hash
		},
		CheckPassword: func(password, hash string) bool { return checkPassword(hash, password) },
		TOTPSecret: func(s *Subject) (string, error) {
			a, err := k.row(s.ID)
			if err != nil || !a.TOTPOn {
				return "", err
			}
			return a.TOTPSecret, nil
		},
		ClaimStep:    k.flow.ClaimTOTPStep,
		RecoveryCode: k.flow.VerifyAndConsumeRecoveryCode,
		StartTelegram: func(r *http.Request, s *Subject) (string, string, error) {
			a, err := k.row(s.ID)
			if err != nil {
				return "", "", err
			}
			return k.startTelegramApproval(r, a)
		},
		SendEmailLink: func(r *http.Request, s *Subject) (string, string, error) {
			a, err := k.row(s.ID)
			if err != nil {
				return "", "", err
			}
			return k.sendEmailLink(r, a)
		},
		Issue: func(w http.ResponseWriter, r *http.Request, s *Subject) (string, string) {
			if err := k.Issue(w, r, *s); err != nil {
				logger.Error("%s auth: sign-in could not issue a session for %d: %v", k.cfg.Name, s.ID, err)
				return "", "system_error"
			}
			return k.dest(w, r, s.ID), ""
		},
		Paths: func(*http.Request) (string, string) { return stepPath, "/login" },
		Fail: func(w http.ResponseWriter, r *http.Request, to, key string) {
			param := "e"
			if to == stepPath {
				param = "error"
			}
			http.Redirect(w, r, to+"?"+param+"="+stepFlash(key), http.StatusSeeOther)
		},
		Passed: func(r *http.Request, s *Subject, m twofa.Method) { k.audit(r, s.ID, "2fa_ok method="+string(m)) },
	}
	k.confirm = twofa.ConfirmHost[*Subject]{
		Resolve: func(w http.ResponseWriter, r *http.Request) (*Subject, bool) {
			cur, err := k.Current(w, r)
			if err != nil {
				logger.Error("%s auth: 2FA confirm session lookup: %v", k.cfg.Name, err)
				fail(w, r, http.StatusInternalServerError, "internal_error")
				return nil, false
			}
			if cur == nil {
				fail(w, r, http.StatusUnauthorized, "unauthorized")
				return nil, false
			}
			return &cur.Subject, true
		},
		UserID: func(s *Subject) int64 { return s.ID },
		Methods: func(r *http.Request, s *Subject) (twofa.ConfirmMethods, error) {
			a, err := k.row(s.ID)
			if err != nil {
				return twofa.ConfirmMethods{}, err
			}
			p, enabled, err := k.lookupMethods(a, r)
			return twofa.ConfirmFlags(p, enabled), err
		},
		CheckCode: func(r *http.Request, s *Subject, code string) bool {
			a, err := k.row(s.ID)
			if err != nil {
				logger.Error("%s auth: code check lookup for %d: %v", k.cfg.Name, s.ID, err)
				return false
			}
			return k.totpProof(a, code)
		},
		Passkeys: func() *passkeys.Service { return k.pk },
		Texts: func(r *http.Request, s *Subject) map[string]string {
			lang := k.lang(r, s.ID, "")
			if a, err := k.row(s.ID); err == nil {
				lang = k.lang(r, s.ID, a.Lang)
			}
			t := func(key string) string { return k.t(lang, key) }
			return twofa.ConfirmTexts(t, map[string]string{
				"title":         t("acct.confirm_title"),
				"waiting":       t("acct.tg_waiting"),
				"denied":        t("acct.tg_denied"),
				"expired":       t("acct.tg_expired"),
				"failed":        t("acct.tg_failed"),
				"cancel":        t("acct.step_cancel_short"),
				"telegram_send": t("acct.tg_send"),
				"email_send":    t("tfa_login_email_btn"),
				"email_sent":    t("tfa_login_email_sent"),
				"email_wait":    t("acct.email_wait"),
				"email_failed":  t("acct.email_failed"),
			})
		},
		StartTelegram: func(r *http.Request, s *Subject) (string, string, error) {
			a, err := k.row(s.ID)
			if err != nil {
				return "", "", err
			}
			return k.startTelegramApproval(r, a)
		},
		SendEmail: func(r *http.Request, s *Subject) (string, string, error) {
			a, err := k.row(s.ID)
			if err != nil {
				return "", "", err
			}
			return k.sendEmailLink(r, a)
		},
		Tenant: func() string { return k.cfg.Prefix },
		Allow: func(w http.ResponseWriter, r *http.Request, s *Subject, bucket string) bool {
			if !k.limits.Allow(fmt.Sprintf("confirm:%s:%d", bucket, s.ID), 10, time.Minute) {
				logger.Warn("%s auth: 2FA confirm rate limit user=%d bucket=%s", k.cfg.Name, s.ID, bucket)
				fail(w, r, http.StatusTooManyRequests, "too_many")
				return false
			}
			return true
		},
		JSON: func(w http.ResponseWriter, r *http.Request, v any) { jsonWrite(w, http.StatusOK, v) },
		Fail: fail,
	}
}

const stepPath = "/auth/2fa"

// stepFlash turns a key of twofa.SignIn into the kit's own acct.flash name.
func stepFlash(key string) string {
	switch key {
	case "too_many_attempts":
		return "too_many"
	case "invalid_credentials":
		return "invalid_code"
	}
	return key
}

func (k *Kit) StepView(r *http.Request, lang string) (StepView, string) {
	st, code := k.Step(r)
	if st == nil {
		return StepView{}, code
	}
	m := st.View()
	v := StepView{
		Lang:     lang,
		CSRF:     csrfkit.Token(r),
		TOTP:     m.TOTP,
		Telegram: m.Telegram,
		Email:    m.Email,
		Passkey:  m.Passkey,
		Password: m.Password,
		All:      m.All,
	}
	if e := r.URL.Query().Get("error"); e != "" {
		v.Err = "acct.flash." + e
	}
	return v, ""
}
