package twofa

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/limiter"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
)

const (
	// PendingCookie holds the token of a sign-in waiting for its second step.
	PendingCookie = "mfa_pending"
	pendingTTL    = 5 * time.Minute

	stepAttempts = 6
	stepWindow   = 5 * time.Minute
)

// SignIn is the second step of signing in: it decides whether a sign-in needs
// one, remembers the pending sign-in in a cookie, and serves every way of
// completing it (authenticator or recovery code, password, passkey, Telegram,
// email link) with one attempt limit per person. Products supply the account
// data, how a session is issued and where their pages live.
//
// Error keys handed to Fail: session_expired, system_error, invalid_code,
// invalid_credentials, too_many_attempts, or whatever Issue returned.
type SignIn[U any] struct {
	Cookie   string
	NewToken func(userID int64) (string, error)
	Parse    func(token string) (int64, error)
	Load     func(userID int64) (U, error)
	ID       func(u U) int64
	Methods  func(r *http.Request, u U) (Prefs, []Method)
	// Proof lists what can confirm a protected action or a password reset (see
	// Engine.Proof). A lookup that fails must be an error, never a shorter list.
	Proof func(r *http.Request, u U) (Prefs, []Method, error)

	PasswordHash  func(u U) string
	CheckPassword func(password, hash string) bool
	// TOTPSecret returns the opened authenticator secret, "" when there is none.
	TOTPSecret   func(u U) (string, error)
	ClaimStep    func(userID, step int64) bool
	RecoveryCode func(userID int64, code string) bool

	StartTelegram func(r *http.Request, u U) (token, secret string, err error)
	SendEmailLink func(r *http.Request, u U) (token, secret string, err error)

	// Issue starts the session and returns where to go next. A non-empty
	// errCode means no session was started.
	Issue func(w http.ResponseWriter, r *http.Request, u U) (dest, errCode string)
	// Paths returns the page of the second step and the sign-in page.
	Paths func(r *http.Request) (step, login string)
	// Fail shows the error key and sends the browser to a path.
	Fail func(w http.ResponseWriter, r *http.Request, to, key string)
	// Passed, when set, is told when the step is complete and the session issued.
	Passed func(r *http.Request, u U, m Method)

	limits limiter.Window
}

func (s *SignIn[U]) cookie() string {
	if s.Cookie != "" {
		return s.Cookie
	}
	return PendingCookie
}

func (s *SignIn[U]) setPending(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookie(), Value: token, Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
		Expires: time.Now().Add(pendingTTL), MaxAge: int(pendingTTL.Seconds()),
	})
}

// ClearPending drops the pending sign-in cookie.
func (s *SignIn[U]) ClearPending(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookie(), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
}

// allow counts one attempt. The in-process window keeps the limit when Redis
// cannot answer.
func (s *SignIn[U]) allow(what string, userID int64) bool {
	return allowAttempt(&s.limits, fmt.Sprintf("2fa_step:%s:%d", what, userID))
}

func allowAttempt(limits *limiter.Window, key string) bool {
	if !limits.Allow(key, stepAttempts, stepWindow) {
		return false
	}
	ok, _, err := redis.Allow(key, stepAttempts, stepWindow)
	if err != nil {
		logger.Error("AUTH 2fa attempt limit unavailable in Redis, using this process only key=%s err=%v", key, err)
		return true
	}
	return ok
}

// Start opens a pending sign-in for a person who passed the first step by the
// given route, whatever their preferences say.
func (s *SignIn[U]) Start(w http.ResponseWriter, userID int64, via Via) error {
	token, err := s.NewToken(userID)
	if err != nil {
		return fmt.Errorf("pending sign-in token for user %d: %w", userID, err)
	}
	if m := firstMethodOf(via); m != "" {
		if err := MarkFirst(token, m); err != nil {
			return fmt.Errorf("recording the %s sign-in of user %d: %w", via, userID, err)
		}
	}
	s.setPending(w, token)
	return nil
}

// Begin opens a pending sign-in when the person needs a second step, and
// reports whether they do.
func (s *SignIn[U]) Begin(w http.ResponseWriter, r *http.Request, u U, via Via) (needed bool, err error) {
	prefs, enabled := s.Methods(r, u)
	if !prefs.NeedsStep(via, enabled) {
		return false, nil
	}
	if err := s.Start(w, s.ID(u), via); err != nil {
		return true, err
	}
	logger.Info("AUTH 2fa_required uid=%d via=%s loc=%s", s.ID(u), via, logger.LocationFromRequest(r))
	return true, nil
}

// Enter finishes the first step: it sends the browser to the second step when
// one is needed and otherwise starts the session.
func (s *SignIn[U]) Enter(w http.ResponseWriter, r *http.Request, u U, via Via) {
	step, login := s.Paths(r)
	needed, err := s.Begin(w, r, u, via)
	if err != nil {
		logger.Error("AUTH 2fa_step could not be started uid=%d via=%s err=%v", s.ID(u), via, err)
		s.Fail(w, r, login, "system_error")
		return
	}
	if needed {
		http.Redirect(w, r, step, http.StatusSeeOther)
		return
	}
	s.Session(w, r, u)
}

// Session starts the session without looking at a second step, for sign-ins
// that already had one elsewhere (single sign-on), and sends the browser on.
func (s *SignIn[U]) Session(w http.ResponseWriter, r *http.Request, u U) {
	dest, code := s.Issue(w, r, u)
	if code != "" {
		_, login := s.Paths(r)
		s.Fail(w, r, login, code)
		return
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

// Pending returns the sign-in waiting for its second step, or the error key.
func (s *SignIn[U]) Pending(r *http.Request) (*Step[U], string) {
	c, err := r.Cookie(s.cookie())
	if err != nil || c.Value == "" {
		return nil, "session_expired"
	}
	id, err := s.Parse(c.Value)
	if err != nil {
		logger.Warn("AUTH 2fa_step token invalid path=%s err=%v", r.URL.Path, err)
		return nil, "session_expired"
	}
	u, err := s.Load(id)
	if err != nil {
		logger.Error("AUTH 2fa_step user load failed uid=%d err=%v", id, err)
		return nil, "session_expired"
	}
	prefs, enabled := s.Methods(r, u)
	st, err := NewStep(u, id, c.Value, prefs, enabled, s.PasswordHash(u) != "")
	if err != nil {
		logger.Error("AUTH 2fa_step progress read failed uid=%d err=%v", id, err)
		return nil, "system_error"
	}
	return st, ""
}

// PendingOrLogin is Pending for a page or form: without a pending sign-in it
// answers the request itself and returns nil.
func (s *SignIn[U]) PendingOrLogin(w http.ResponseWriter, r *http.Request) *Step[U] {
	st, code := s.Pending(r)
	if st == nil {
		logger.Warn("AUTH 2fa_step no pending sign-in path=%s code=%s loc=%s", r.URL.Path, code, logger.LocationFromRequest(r))
		_, login := s.Paths(r)
		s.Fail(w, r, login, code)
	}
	return st
}

// View is what the page of the second step shows.
type View struct {
	TOTP, Telegram, Email, Passkey, Password, All bool
}

func (s *Step[U]) View() View {
	return View{
		TOTP:     s.Open(MethodTOTP),
		Telegram: s.Open(MethodTelegram),
		Email:    s.Open(MethodEmail),
		Passkey:  s.Open(MethodPasskey),
		Password: s.Open(MethodPassword),
		All:      s.Prefs.All,
	}
}

func (s *SignIn[U]) refused(r *http.Request, st *Step[U], m Method) {
	logger.Warn("AUTH 2fa_step wrong %s uid=%d loc=%s", m, st.UserID, logger.LocationFromRequest(r))
}

// CheckCode verifies an authenticator or recovery code for a pending sign-in
// and returns the error key, "" when it is right.
func (s *SignIn[U]) CheckCode(r *http.Request, st *Step[U], code string) string {
	if !s.allow("totp", st.UserID) {
		logger.Warn("AUTH 2fa_step too many codes uid=%d loc=%s", st.UserID, logger.LocationFromRequest(r))
		return "too_many_attempts"
	}
	secret, err := s.TOTPSecret(st.User)
	if err != nil {
		logger.Error("AUTH 2fa_step authenticator secret could not be opened uid=%d err=%v", st.UserID, err)
	}
	code = strings.TrimSpace(code)
	if secret != "" {
		if step, ok := VerifyStep(secret, code, time.Now()); ok {
			if s.ClaimStep(st.UserID, step) {
				return ""
			}
			logger.Warn("AUTH 2fa_step code used twice uid=%d loc=%s", st.UserID, logger.LocationFromRequest(r))
		}
	}
	if s.RecoveryCode(st.UserID, code) {
		logger.Warn("AUTH 2fa_step recovery code used uid=%d loc=%s", st.UserID, logger.LocationFromRequest(r))
		return ""
	}
	if err != nil {
		return "system_error"
	}
	s.refused(r, st, MethodTOTP)
	return "invalid_code"
}

// ConfirmReset checks the second factor of a password reset, which is asked
// whatever the person chose for signing in. code is the authenticator or
// recovery code, and a Telegram approval or a passkey was recorded earlier by a
// ConfirmHost of the same tenant. asked is false when the account has nothing
// to ask for; errKey is "" when the reset may go on.
func (s *SignIn[U]) ConfirmReset(r *http.Request, u U, tenant, code string) (asked bool, errKey string) {
	prefs, enabled, err := s.Proof(r, u)
	if err != nil {
		logger.Error("AUTH password reset methods lookup failed uid=%d err=%v", s.ID(u), err)
		return true, "system_error"
	}
	methods := ResetMethods(enabled)
	if len(methods) == 0 {
		return false, ""
	}
	return true, s.prove(r, &Step[U]{User: u, UserID: s.ID(u), Prefs: prefs, Enabled: methods}, tenant, code, "password reset")
}

// Confirm checks the second factor of a protected action of a signed-in person.
// code is the authenticator or recovery code that came with the form; anything
// else was recorded earlier by a ConfirmHost of the same tenant. It returns ""
// when the action may go on, or proof_required, invalid_code,
// too_many_attempts or system_error.
func (s *SignIn[U]) Confirm(r *http.Request, u U, tenant, code string) (errKey string) {
	prefs, enabled, err := s.Proof(r, u)
	if err != nil {
		logger.Error("AUTH confirmation methods lookup failed uid=%d err=%v", s.ID(u), err)
		return "system_error"
	}
	return s.prove(r, &Step[U]{User: u, UserID: s.ID(u), Prefs: prefs, Enabled: enabled}, tenant, code, "protected action")
}

// PasswordOK checks the password of an account that has one. An account without
// a password passes, because there is nothing to ask for. The error keys are
// wrong_password and too_many_attempts.
func (s *SignIn[U]) PasswordOK(r *http.Request, u U, password string) (errKey string) {
	hash := s.PasswordHash(u)
	if hash == "" {
		return ""
	}
	uid := s.ID(u)
	if !s.allow("confirm-password", uid) {
		logger.Warn("AUTH confirmation too many passwords uid=%d loc=%s", uid, logger.LocationFromRequest(r))
		return "too_many_attempts"
	}
	if !s.CheckPassword(password, hash) {
		logger.Warn("AUTH confirmation wrong password uid=%d loc=%s", uid, logger.LocationFromRequest(r))
		return "wrong_password"
	}
	return ""
}

// ConfirmWithPassword is Confirm for actions that also ask for the password.
func (s *SignIn[U]) ConfirmWithPassword(r *http.Request, u U, tenant, password, code string) (errKey string) {
	if key := s.PasswordOK(r, u, password); key != "" {
		return key
	}
	return s.Confirm(r, u, tenant, code)
}

// RefusalKey is the shared text for a refused confirmation, for products that
// do not tell a wrong password from a missing second factor.
func RefusalKey(errKey string) string {
	if errKey == "proof_required" || errKey == "wrong_password" {
		return "auth_failed"
	}
	return errKey
}

// prove checks the methods in st.Enabled for one action, named in the log.
func (s *SignIn[U]) prove(r *http.Request, st *Step[U], tenant, code, action string) (errKey string) {
	codeOK := false
	if strings.TrimSpace(code) != "" && st.Has(MethodTOTP) {
		if key := s.CheckCode(r, st, code); key != "" {
			return key
		}
		codeOK = true
	}
	ok, err := st.Prefs.ProofSatisfied(tenant, st.UserID, st.Enabled, codeOK)
	if err != nil {
		logger.Error("AUTH %s proof check failed uid=%d err=%v", action, st.UserID, err)
		return "system_error"
	}
	if !ok {
		logger.Warn("AUTH %s without a second factor refused uid=%d loc=%s", action, st.UserID, logger.LocationFromRequest(r))
		return "proof_required"
	}
	return ""
}

// ValidCode verifies an authenticator or recovery code and uses it up, for
// ConfirmHost.CheckCode.
func (s *SignIn[U]) ValidCode(r *http.Request, u U, code string) bool {
	return s.CheckCode(r, &Step[U]{User: u, UserID: s.ID(u)}, code) == ""
}

// Code is the form with the authenticator or recovery code (field "code").
func (s *SignIn[U]) Code(w http.ResponseWriter, r *http.Request) {
	st := s.PendingOrLogin(w, r)
	if st == nil {
		return
	}
	page, _ := s.Paths(r)
	if !st.Open(MethodTOTP) {
		http.Redirect(w, r, page, http.StatusSeeOther)
		return
	}
	if key := s.CheckCode(r, st, r.FormValue("code")); key != "" {
		s.Fail(w, r, page, key)
		return
	}
	s.finish(w, r, st, MethodTOTP)
}

// Password is the form with the password (field "password").
func (s *SignIn[U]) Password(w http.ResponseWriter, r *http.Request) {
	st := s.PendingOrLogin(w, r)
	if st == nil {
		return
	}
	page, _ := s.Paths(r)
	hash := s.PasswordHash(st.User)
	if !st.Open(MethodPassword) || hash == "" {
		http.Redirect(w, r, page, http.StatusSeeOther)
		return
	}
	if !s.allow("password", st.UserID) {
		logger.Warn("AUTH 2fa_step too many passwords uid=%d loc=%s", st.UserID, logger.LocationFromRequest(r))
		s.Fail(w, r, page, "too_many_attempts")
		return
	}
	if !s.CheckPassword(r.FormValue("password"), hash) {
		s.refused(r, st, MethodPassword)
		s.Fail(w, r, page, "invalid_credentials")
		return
	}
	s.finish(w, r, st, MethodPassword)
}

func (s *SignIn[U]) finish(w http.ResponseWriter, r *http.Request, st *Step[U], m Method) {
	page, login := s.Paths(r)
	complete, err := st.Finish(m)
	if err != nil {
		logger.Error("AUTH 2fa_step could not record method=%s uid=%d err=%v", m, st.UserID, err)
		s.Fail(w, r, page, "system_error")
		return
	}
	if !complete {
		http.Redirect(w, r, page, http.StatusSeeOther)
		return
	}
	dest, code := s.complete(w, r, st, m)
	if code != "" {
		s.Fail(w, r, login, code)
		return
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func (s *SignIn[U]) complete(w http.ResponseWriter, r *http.Request, st *Step[U], m Method) (dest, errCode string) {
	s.ClearPending(w)
	dest, errCode = s.Issue(w, r, st.User)
	if errCode != "" {
		return "", errCode
	}
	logger.Info("AUTH 2fa_ok uid=%d method=%s loc=%s", st.UserID, m, logger.LocationFromRequest(r))
	if s.Passed != nil {
		s.Passed(r, st.User, m)
	}
	return dest, ""
}

// PasskeyUser and PasskeyDone are the StepUser and StepDone of passkeys.Handlers.
func (s *SignIn[U]) PasskeyUser(r *http.Request) (int64, bool) {
	st, _ := s.Pending(r)
	if st == nil {
		return 0, false
	}
	return st.UserID, true
}

func (s *SignIn[U]) PasskeyDone(w http.ResponseWriter, r *http.Request, userID int64) (string, string, error) {
	st, code := s.Pending(r)
	if st == nil {
		return "", code, nil
	}
	if st.UserID != userID || !st.Has(MethodPasskey) {
		return "", "session_expired", nil
	}
	complete, err := st.Finish(MethodPasskey)
	if err != nil {
		return "", "", fmt.Errorf("recording the passkey step of user %d: %w", userID, err)
	}
	if !complete {
		page, _ := s.Paths(r)
		return page, "", nil
	}
	dest, code := s.complete(w, r, st, MethodPasskey)
	return dest, code, nil
}

// PasskeyStart is the Start2FA of passkeys.Handlers.
func (s *SignIn[U]) PasskeyStart(w http.ResponseWriter, r *http.Request, userID int64) (string, error) {
	if err := s.Start(w, userID, ViaPasskey); err != nil {
		return "", err
	}
	page, _ := s.Paths(r)
	return page, nil
}

func stepJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logger.Error("AUTH 2fa_step write response failed err=%v", err)
	}
}

func (s *SignIn[U]) host() StepHost[U] {
	limited := func(what string, send func(*http.Request, U) (string, string, error)) func(*http.Request, *Step[U]) (string, string, error) {
		return func(r *http.Request, st *Step[U]) (string, string, error) {
			if !s.allow(what, st.UserID) {
				return "", "", ErrTooMany
			}
			return send(r, st.User)
		}
	}
	return StepHost[U]{
		Load:          s.Pending,
		StartTelegram: limited("telegram", s.StartTelegram),
		SendEmailLink: limited("email", s.SendEmailLink),
		Complete: func(w http.ResponseWriter, r *http.Request, st *Step[U], m Method) (string, string) {
			return s.complete(w, r, st, m)
		},
		JSON: func(w http.ResponseWriter, r *http.Request, v any) { stepJSON(w, http.StatusOK, v) },
		Fail: func(w http.ResponseWriter, r *http.Request, status int, key string) {
			stepJSON(w, status, map[string]string{"error": key})
		},
	}
}

func (s *SignIn[U]) TelegramStart(w http.ResponseWriter, r *http.Request) {
	s.host().TelegramStart(w, r)
}
func (s *SignIn[U]) EmailStart(w http.ResponseWriter, r *http.Request) { s.host().EmailStart(w, r) }
func (s *SignIn[U]) Poll(w http.ResponseWriter, r *http.Request)       { s.host().Poll(w, r) }
