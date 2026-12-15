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
	p := k.prefs.Get(a.ID)
	enabled := p.Enabled(a.TOTPOn, k.telegramLinked(a))
	if has, err := k.pk.HasUsable(a.ID, hostOf(r)); err != nil {
		logger.Error("%s auth: passkey lookup for %d: %v", k.cfg.Name, a.ID, err)
	} else if has {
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
	return p, enabled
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

func (k *Kit) confirmAction(r *http.Request, a row, skipPassword bool) bool {
	if !k.limits.Allow(fmt.Sprintf("confirm:%d", a.ID), 8, 10*time.Minute) {
		logger.Warn("%s auth: confirmation rate limit user=%d loc=%s", k.cfg.Name, a.ID, logger.LocationFromRequest(r))
		return false
	}
	if !skipPassword && a.Hash != "" && !checkPassword(a.Hash, r.FormValue("password")) {
		logger.Warn("%s auth: wrong password on a protected action user=%d loc=%s", k.cfg.Name, a.ID, logger.LocationFromRequest(r))
		return false
	}
	prefs, enabled := k.methodsFor(a, r)
	ok, err := prefs.ProofSatisfied(k.cfg.Prefix, a.ID, enabled, k.totpProof(a, r.FormValue("totp_code")))
	if err != nil {
		logger.Error("%s auth: second-factor proof check failed user=%d: %v", k.cfg.Name, a.ID, err)
		return false
	}
	if !ok {
		logger.Warn("%s auth: second factor missing on a protected action user=%d loc=%s", k.cfg.Name, a.ID, logger.LocationFromRequest(r))
	}
	return ok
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
	k.step = twofa.StepHost[*Subject]{
		Load: k.Step,
		StartTelegram: func(r *http.Request, st *Step) (string, string, error) {
			if !k.limits.Allow(fmt.Sprintf("tgstart:%d", st.UserID), 6, 5*time.Minute) {
				return "", "", errors.New("too many Telegram approval requests")
			}
			a, err := k.row(st.UserID)
			if err != nil {
				return "", "", err
			}
			return k.startTelegramApproval(r, a)
		},
		SendEmailLink: func(r *http.Request, st *Step) (string, string, error) {
			a, err := k.row(st.UserID)
			if err != nil {
				return "", "", err
			}
			return k.sendEmailLink(r, a)
		},
		Complete: func(w http.ResponseWriter, r *http.Request, st *Step) (string, string) {
			if err := k.Issue(w, r, *st.User); err != nil {
				logger.Error("%s auth: 2fa step could not issue a session for %d: %v", k.cfg.Name, st.UserID, err)
				return "", "system_error"
			}
			return k.dest(w, r, st.UserID), ""
		},
		JSON: func(w http.ResponseWriter, r *http.Request, v any) { jsonWrite(w, http.StatusOK, v) },
		Fail: fail,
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
		Methods: func(s *Subject) (bool, bool, bool, error) {
			a, err := k.row(s.ID)
			if err != nil {
				return false, false, false, err
			}
			p := k.prefs.Get(a.ID)
			enabled := p.Enabled(a.TOTPOn, k.telegramLinked(a))
			all, tg, email := twofa.ConfirmFlags(p, enabled)
			return all, tg, email, nil
		},
		Texts: func(r *http.Request, s *Subject) map[string]string {
			lang := k.lang(r, s.ID, "")
			if a, err := k.row(s.ID); err == nil {
				lang = k.lang(r, s.ID, a.Lang)
			}
			t := func(key string) string { return k.t(lang, key) }
			return map[string]string{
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
			}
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

func (k *Kit) stepRedirect(w http.ResponseWriter, r *http.Request, query string) {
	http.Redirect(w, r, "/auth/2fa"+query, http.StatusSeeOther)
}

func (k *Kit) stepComplete(w http.ResponseWriter, r *http.Request, st *Step, m twofa.Method) {
	complete, err := st.Finish(m)
	if err != nil {
		logger.Error("%s auth: 2fa step could not record %s for %d: %v", k.cfg.Name, m, st.UserID, err)
		k.stepRedirect(w, r, "?error=system_error")
		return
	}
	if !complete {
		k.stepRedirect(w, r, "")
		return
	}
	if err := k.Issue(w, r, *st.User); err != nil {
		logger.Error("%s auth: 2fa complete could not issue a session for %d: %v", k.cfg.Name, st.UserID, err)
		k.stepRedirect(w, r, "?error=system_error")
		return
	}
	k.audit(r, st.UserID, "2fa_ok method="+string(m))
	http.Redirect(w, r, k.dest(w, r, st.UserID), http.StatusSeeOther)
}

func (k *Kit) loadStepOrLogin(w http.ResponseWriter, r *http.Request) (*Step, row, bool) {
	st, code := k.Step(r)
	if st == nil {
		http.Redirect(w, r, "/login?e="+code, http.StatusSeeOther)
		return nil, row{}, false
	}
	a, err := k.row(st.UserID)
	if err != nil {
		logger.Error("%s auth: 2fa step account: %v", k.cfg.Name, err)
		k.stepRedirect(w, r, "?error=system_error")
		return nil, row{}, false
	}
	return st, a, true
}

func (k *Kit) stepTOTP(w http.ResponseWriter, r *http.Request) {
	st, a, ok := k.loadStepOrLogin(w, r)
	if !ok {
		return
	}
	if !st.Open(twofa.MethodTOTP) {
		k.stepRedirect(w, r, "")
		return
	}
	if !k.limits.Allow(fmt.Sprintf("totp:%d", st.UserID), 6, 5*time.Minute) {
		logger.Warn("%s auth: 2fa_totp rate limit uid=%d loc=%s", k.cfg.Name, st.UserID, logger.LocationFromRequest(r))
		k.stepRedirect(w, r, "?error=too_many")
		return
	}
	if !k.totpProof(a, r.FormValue("code")) {
		logger.Warn("%s auth: 2fa_totp bad code uid=%d loc=%s", k.cfg.Name, st.UserID, logger.LocationFromRequest(r))
		k.stepRedirect(w, r, "?error=invalid_code")
		return
	}
	k.stepComplete(w, r, st, twofa.MethodTOTP)
}

func (k *Kit) stepPassword(w http.ResponseWriter, r *http.Request) {
	st, a, ok := k.loadStepOrLogin(w, r)
	if !ok {
		return
	}
	if !st.Open(twofa.MethodPassword) || a.Hash == "" {
		k.stepRedirect(w, r, "")
		return
	}
	if !k.limits.Allow(fmt.Sprintf("tfapw:%d", st.UserID), 6, 5*time.Minute) {
		logger.Warn("%s auth: 2fa_password rate limit uid=%d loc=%s", k.cfg.Name, st.UserID, logger.LocationFromRequest(r))
		k.stepRedirect(w, r, "?error=too_many")
		return
	}
	if !checkPassword(a.Hash, r.FormValue("password")) {
		logger.Warn("%s auth: 2fa_password bad password uid=%d loc=%s", k.cfg.Name, st.UserID, logger.LocationFromRequest(r))
		k.stepRedirect(w, r, "?error=invalid_code")
		return
	}
	k.stepComplete(w, r, st, twofa.MethodPassword)
}

func (k *Kit) StepView(r *http.Request, lang string) (StepView, string) {
	st, code := k.Step(r)
	if st == nil {
		return StepView{}, code
	}
	v := StepView{
		Lang:     lang,
		CSRF:     csrfkit.Token(r),
		TOTP:     st.Open(twofa.MethodTOTP),
		Telegram: st.Open(twofa.MethodTelegram),
		Email:    st.Open(twofa.MethodEmail),
		Passkey:  st.Open(twofa.MethodPasskey),
		Password: st.Open(twofa.MethodPassword),
		All:      st.Prefs.All,
	}
	if e := r.URL.Query().Get("error"); e != "" {
		v.Err = "acct.flash." + e
	}
	return v, ""
}
