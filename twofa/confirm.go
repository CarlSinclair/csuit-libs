package twofa

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/CarlSinclair/csuit-libs/csrfkit"
	"github.com/CarlSinclair/csuit-libs/limiter"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/passkeys"
)

// ConfirmMethods is what the confirm dialog can offer a person.
type ConfirmMethods struct {
	All, TOTP, Telegram, Passkey, Email bool
}

// ConfirmFlags turns a method list into what the dialog offers, by the same
// rule ProofSatisfied decides with.
func ConfirmFlags(p Prefs, enabled []Method) ConfirmMethods {
	out := ConfirmMethods{All: p.All}
	for _, m := range p.ProofMethods(enabled) {
		switch m {
		case MethodTOTP:
			out.TOTP = true
		case MethodTelegram:
			out.Telegram = true
		case MethodPasskey:
			out.Passkey = true
		case MethodEmail:
			out.Email = true
		}
	}
	return out
}

// ConfirmHost carries the endpoints a signed-in person's confirm dialog calls
// (config, authenticator code, Telegram start, passkey, email send and poll).
// Each product supplies how it finds the person, reads their methods and sends
// and checks codes; the endpoints themselves, their logging and their proof
// recording live here once.
type ConfirmHost[U any] struct {
	Resolve func(w http.ResponseWriter, r *http.Request) (U, bool)
	UserID  func(u U) int64
	Methods func(r *http.Request, u U) (ConfirmMethods, error)
	Texts   func(r *http.Request, u U) map[string]string
	// CheckCode verifies an authenticator or recovery code and uses it up.
	CheckCode     func(r *http.Request, u U, code string) bool
	Passkeys      func() *passkeys.Service
	StartTelegram func(r *http.Request, u U) (token, secret string, err error)
	SendEmail     func(r *http.Request, u U) (token, secret string, err error)
	Tenant        func() string
	Allow         func(w http.ResponseWriter, r *http.Request, u U, bucket string) bool
	JSON          func(w http.ResponseWriter, r *http.Request, v any)
	Fail          func(w http.ResponseWriter, r *http.Request, status int, key string)
}

var confirmLimits limiter.Window

// ConfirmTexts adds the wording every product shares to a product's own texts
// for the dialog.
func ConfirmTexts(t func(key string) string, own map[string]string) map[string]string {
	for name, key := range map[string]string{
		"code_label":        "tfa_code",
		"code_hint":         "tfa_confirm_code_hint",
		"code_send":         "tfa_confirm_code_btn",
		"code_invalid":      "tfa_confirm_code_invalid",
		"code_wait":         "too_many_attempts",
		"passkey_send":      "tfa_confirm_passkey_btn",
		"passkey_wait":      "tfa_confirm_passkey_wait",
		"passkey_cancelled": "tfa_confirm_passkey_cancelled",
		"passkey_failed":    "tfa_confirm_passkey_failed",
	} {
		own[name] = t(key)
	}
	return own
}

func (h ConfirmHost[U]) allowed(w http.ResponseWriter, r *http.Request, u U, bucket string) bool {
	return h.Allow == nil || h.Allow(w, r, u, bucket)
}

// open finds the person and their methods, or answers the request.
func (h ConfirmHost[U]) open(w http.ResponseWriter, r *http.Request) (u U, m ConfirmMethods, ok bool) {
	w.Header().Set("Cache-Control", "no-store")
	u, ok = h.Resolve(w, r)
	if !ok {
		return u, m, false
	}
	m, err := h.Methods(r, u)
	if err != nil {
		logger.Error("AUTH 2fa_confirm methods lookup failed uid=%d err=%v", h.UserID(u), err)
		h.Fail(w, r, http.StatusInternalServerError, "system_error")
		return u, m, false
	}
	return u, m, true
}

// offers answers the request when the person does not have that method.
func (h ConfirmHost[U]) offers(w http.ResponseWriter, r *http.Request, u U, m Method, on bool) bool {
	if !on {
		logger.Warn("AUTH 2fa_confirm refused, method not offered uid=%d method=%s", h.UserID(u), m)
		h.Fail(w, r, http.StatusBadRequest, "invalid_request")
	}
	return on
}

func (h ConfirmHost[U]) posted(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	h.Fail(w, r, http.StatusMethodNotAllowed, "invalid_request")
	return false
}

// proven records a method as given and answers the dialog.
func (h ConfirmHost[U]) proven(w http.ResponseWriter, r *http.Request, uid int64, m Method, failKey string) {
	if err := MarkReauth(h.Tenant(), uid, m); err != nil {
		logger.Error("AUTH 2fa_confirm could not record approval uid=%d method=%s err=%v", uid, m, err)
		h.Fail(w, r, http.StatusInternalServerError, failKey)
		return
	}
	h.JSON(w, r, map[string]any{"status": "approved"})
}

func (h ConfirmHost[U]) Config(w http.ResponseWriter, r *http.Request) {
	u, m, ok := h.open(w, r)
	if !ok {
		return
	}
	h.JSON(w, r, map[string]any{"totp": m.TOTP, "telegram": m.Telegram, "passkey": m.Passkey, "email": m.Email, "all": m.All, "csrf": csrfkit.Token(r), "t": h.Texts(r, u)})
}

// Code checks an authenticator or recovery code (field "code") typed in the
// dialog, for actions whose own form has no field for it.
func (h ConfirmHost[U]) Code(w http.ResponseWriter, r *http.Request) {
	if !h.posted(w, r) {
		return
	}
	u, m, ok := h.open(w, r)
	if !ok || !h.offers(w, r, u, MethodTOTP, m.TOTP) || !h.allowed(w, r, u, "verify") {
		return
	}
	uid := h.UserID(u)
	if !allowAttempt(&confirmLimits, fmt.Sprintf("2fa_confirm:%s:%d", h.Tenant(), uid)) {
		logger.Warn("AUTH 2fa_confirm too many codes uid=%d loc=%s", uid, logger.LocationFromRequest(r))
		h.Fail(w, r, http.StatusTooManyRequests, "too_many_attempts")
		return
	}
	if !h.CheckCode(r, u, r.FormValue("code")) {
		logger.Warn("AUTH 2fa_confirm wrong code uid=%d loc=%s", uid, logger.LocationFromRequest(r))
		h.Fail(w, r, http.StatusBadRequest, "invalid_code")
		return
	}
	h.proven(w, r, uid, MethodTOTP, "system_error")
}

func (h ConfirmHost[U]) PasskeyBegin(w http.ResponseWriter, r *http.Request) {
	if !h.posted(w, r) {
		return
	}
	u, m, ok := h.open(w, r)
	if !ok || !h.offers(w, r, u, MethodPasskey, m.Passkey) {
		return
	}
	assertion, token, err := h.Passkeys().BeginLogin(r)
	if err != nil {
		logger.Error("AUTH 2fa_confirm passkey begin failed uid=%d err=%v", h.UserID(u), err)
		h.Fail(w, r, http.StatusInternalServerError, "system_error")
		return
	}
	h.JSON(w, r, map[string]any{"options": assertion, "token": token})
}

// PasskeyFinish accepts a passkey of the same account only.
func (h ConfirmHost[U]) PasskeyFinish(w http.ResponseWriter, r *http.Request) {
	if !h.posted(w, r) {
		return
	}
	u, m, ok := h.open(w, r)
	if !ok || !h.offers(w, r, u, MethodPasskey, m.Passkey) {
		return
	}
	uid := h.UserID(u)
	got, err := h.Passkeys().FinishLogin(r, r.URL.Query().Get("t"))
	if err != nil || got != uid {
		logger.Warn("AUTH 2fa_confirm passkey refused uid=%d got=%d loc=%s err=%v", uid, got, logger.LocationFromRequest(r), err)
		h.Fail(w, r, http.StatusBadRequest, "invalid_code")
		return
	}
	h.proven(w, r, uid, MethodPasskey, "system_error")
}

func (h ConfirmHost[U]) Start(w http.ResponseWriter, r *http.Request) {
	u, m, ok := h.open(w, r)
	if !ok || !h.offers(w, r, u, MethodTelegram, m.Telegram) || !h.allowed(w, r, u, "tg") {
		return
	}
	token, secret, err := h.StartTelegram(r, u)
	if err != nil {
		logger.Error("AUTH 2fa_confirm start failed uid=%d err=%v", h.UserID(u), err)
		h.Fail(w, r, http.StatusBadGateway, "tfa_login_telegram_failed")
		return
	}
	logger.Info("AUTH 2fa_confirm sent uid=%d", h.UserID(u))
	h.JSON(w, r, map[string]any{"token": token, "secret": secret})
}

func (h ConfirmHost[U]) Poll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	u, ok := h.Resolve(w, r)
	if !ok {
		return
	}
	uid := h.UserID(u)
	status, approvedUID, method := PollApprovalMethod(r.URL.Query().Get("t"), r.Header.Get("X-Login-Secret"))
	if status != "approved" {
		h.JSON(w, r, map[string]any{"status": status})
		return
	}
	if approvedUID != uid {
		logger.Warn("AUTH 2fa_confirm approval for another account uid=%d approved_uid=%d", uid, approvedUID)
		h.JSON(w, r, map[string]any{"status": "expired"})
		return
	}
	h.proven(w, r, uid, method, "tfa_login_telegram_failed")
}

func (h ConfirmHost[U]) EmailSend(w http.ResponseWriter, r *http.Request) {
	u, m, ok := h.open(w, r)
	if !ok || !h.offers(w, r, u, MethodEmail, m.Email) || !h.allowed(w, r, u, "mail") {
		return
	}
	token, secret, err := h.SendEmail(r, u)
	if err != nil {
		if errors.Is(err, ErrEmailCooldown) {
			h.Fail(w, r, http.StatusTooManyRequests, "tfa_login_email_wait")
			return
		}
		logger.Error("AUTH 2fa_confirm email send failed uid=%d err=%v", h.UserID(u), err)
		h.Fail(w, r, http.StatusBadGateway, "tfa_login_email_failed")
		return
	}
	logger.Info("AUTH 2fa_confirm email sent uid=%d", h.UserID(u))
	h.JSON(w, r, map[string]any{"token": token, "secret": secret})
}
