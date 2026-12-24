// Package entry serves the first step of signing in: the login form (password
// or emailed link) and the page the emailed link opens. What follows, a second
// step or the session, belongs to twofa.SignIn.
package entry

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/CarlSinclair/csuit-libs/authkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/twofa"
	"github.com/CarlSinclair/csuit-libs/validate"
)

// Host is the login of one product. Error keys handed to SignIn.Fail:
// missing_email, captcha_required, invalid_credentials, account_disabled,
// invalid_request, invalid_token, system_error. The only notice is check_email,
// which is also the answer for an address without an account.
type Host[U any] struct {
	SignIn *twofa.SignIn[U]
	DB     func() *sql.DB
	// Captcha reports whether the challenge with this id was solved.
	Captcha func(id string) bool
	// Find returns ok false when no account has the address.
	Find     func(email string) (u U, ok bool, err error)
	Disabled func(u U) bool
	// Register creates an account for an unknown address that asked for a
	// link. Without it nobody can sign up here.
	Register func(r *http.Request, email string) (U, error)
	// SendLink stores a one-time token for the person and emails the link.
	SendLink func(r *http.Request, u U) error
	// SendReset emails the link of the "forgot password" form.
	SendReset func(r *http.Request, u U) error
	// TakeLink spends a token and returns whose it was; ok is false when it is
	// wrong, expired or already used.
	TakeLink func(token string) (u U, ok bool, err error)
	// LinkWithoutPassword emails a link when the account has no password yet.
	LinkWithoutPassword bool
	Notice              func(w http.ResponseWriter, r *http.Request, to, key string)
}

// ForgotPath is the "forgot password" page, the same in every product.
const ForgotPath = "/auth/forgot"

func (h *Host[U]) refused(r *http.Request, id int64, email, reason string) {
	logger.Warn("AUTH password_fail %s uid=%d email=%q loc=%s", reason, id, email, logger.LocationFromRequest(r))
}

// address reads the email field of a form guarded by the captcha. Without one,
// or with the captcha unsolved, the visitor is already on the way back.
func (h *Host[U]) address(w http.ResponseWriter, r *http.Request, back string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	if email == "" {
		h.SignIn.Fail(w, r, back, "missing_email")
		return "", false
	}
	if !h.Captcha(r.FormValue("captcha_id")) {
		logger.Warn("AUTH captcha not solved path=%s loc=%s", r.URL.Path, logger.LocationFromRequest(r))
		h.SignIn.Fail(w, r, back, "captcha_required")
		return "", false
	}
	return email, true
}

// Submit is the login form: fields email, password, captcha_id and action
// ("password" or "magic").
func (h *Host[U]) Submit(w http.ResponseWriter, r *http.Request) {
	authkit.ResolveStay(w, r)
	_, login := h.SignIn.Paths(r)
	loc := logger.LocationFromRequest(r)
	action := r.FormValue("action")
	email, ok := h.address(w, r, login)
	if !ok {
		return
	}
	if action != "password" && action != "magic" {
		logger.Warn("AUTH invalid_request action=%q loc=%s", action, loc)
		h.SignIn.Fail(w, r, login, "invalid_request")
		return
	}
	u, found, err := h.Find(email)
	if err != nil {
		logger.Error("AUTH user lookup failed email=%q loc=%s err=%v", email, loc, err)
		h.SignIn.Fail(w, r, login, "system_error")
		return
	}
	if action == "magic" {
		h.link(w, r, u, found, email, login)
		return
	}

	if found && h.LinkWithoutPassword && h.SignIn.PasswordHash(u) == "" {
		h.link(w, r, u, true, email, login)
		return
	}
	password := r.FormValue("password")
	if key := h.password(r, u, found, email, password); key != "" {
		h.SignIn.Fail(w, r, login, key)
		return
	}
	validate.UpgradePassword(h.DB(), h.SignIn.ID(u), password, h.SignIn.PasswordHash(u))
	h.SignIn.Enter(w, r, u, twofa.ViaPassword)
}

// password returns the error key for a wrong password or a disabled account,
// "" when the person may go on.
func (h *Host[U]) password(r *http.Request, u U, found bool, email, password string) string {
	if !found {
		validate.BurnPasswordCheck(password)
		h.refused(r, 0, email, "no_user")
		return "invalid_credentials"
	}
	id, hash := h.SignIn.ID(u), h.SignIn.PasswordHash(u)
	if hash == "" {
		validate.BurnPasswordCheck(password)
	}
	if hash == "" || !h.SignIn.CheckPassword(password, hash) {
		h.refused(r, id, email, "bad_password")
		return "invalid_credentials"
	}
	if h.Disabled(u) {
		logger.Warn("AUTH password_fail account_disabled uid=%d loc=%s", id, logger.LocationFromRequest(r))
		return "account_disabled"
	}
	return ""
}

// Reauth is the Verify of authkit.Reauth: the password prompt over a page whose
// session ended.
func (h *Host[U]) Reauth(r *http.Request, identity, password string) (int64, string, error) {
	email := strings.ToLower(strings.TrimSpace(identity))
	u, found, err := h.Find(email)
	if err != nil {
		return 0, "", err
	}
	if key := h.password(r, u, found, email, password); key != "" {
		return 0, key, nil
	}
	return h.SignIn.ID(u), "", nil
}

func (h *Host[U]) link(w http.ResponseWriter, r *http.Request, u U, found bool, email, login string) {
	loc := logger.LocationFromRequest(r)
	switch {
	case !found && h.Register == nil:
		logger.Warn("AUTH magic link not sent, no account email=%q loc=%s", email, loc)
		h.Notice(w, r, login, "check_email")
		return
	case !found:
		var err error
		if u, err = h.Register(r, email); err != nil {
			logger.Error("AUTH account could not be created email=%q loc=%s err=%v", email, loc, err)
			h.SignIn.Fail(w, r, login, "system_error")
			return
		}
		logger.Info("AUTH account created for a magic link uid=%d loc=%s", h.SignIn.ID(u), loc)
	case h.Disabled(u):
		logger.Warn("AUTH magic link not sent, account disabled uid=%d loc=%s", h.SignIn.ID(u), loc)
		h.Notice(w, r, login, "check_email")
		return
	}
	if err := h.SendLink(r, u); err != nil {
		logger.Error("AUTH magic link could not be sent uid=%d loc=%s err=%v", h.SignIn.ID(u), loc, err)
		h.SignIn.Fail(w, r, login, "system_error")
		return
	}
	logger.Info("AUTH magic link sent uid=%d loc=%s", h.SignIn.ID(u), loc)
	h.Notice(w, r, login, "check_email")
}

// Verify is the address in the emailed link (parameter "token").
func (h *Host[U]) Verify(w http.ResponseWriter, r *http.Request) {
	_, login := h.SignIn.Paths(r)
	loc := logger.LocationFromRequest(r)
	u, ok, err := h.TakeLink(r.URL.Query().Get("token"))
	if err != nil {
		logger.Error("AUTH magic link could not be checked loc=%s err=%v", loc, err)
		h.SignIn.Fail(w, r, login, "system_error")
		return
	}
	if !ok {
		logger.Warn("AUTH magic link wrong, expired or used loc=%s", loc)
		h.SignIn.Fail(w, r, login, "invalid_token")
		return
	}
	logger.Info("AUTH magic link ok uid=%d loc=%s", h.SignIn.ID(u), loc)
	h.SignIn.Enter(w, r, u, twofa.ViaMagic)
}

// Forgot is the "forgot password" form: it emails the reset link and answers
// the same whether or not the address has an account.
func (h *Host[U]) Forgot(w http.ResponseWriter, r *http.Request) {
	loc := logger.LocationFromRequest(r)
	email, ok := h.address(w, r, ForgotPath)
	if !ok {
		return
	}
	u, found, err := h.Find(email)
	if err != nil {
		logger.Error("AUTH user lookup for a password reset failed email=%q loc=%s err=%v", email, loc, err)
		h.SignIn.Fail(w, r, ForgotPath, "system_error")
		return
	}
	if !found || h.Disabled(u) {
		logger.Warn("AUTH password reset not sent, no active account email=%q loc=%s", email, loc)
		h.Notice(w, r, ForgotPath, "check_email")
		return
	}
	if err := h.SendReset(r, u); err != nil {
		logger.Error("AUTH password reset link could not be sent uid=%d loc=%s err=%v", h.SignIn.ID(u), loc, err)
		h.SignIn.Fail(w, r, ForgotPath, "system_error")
		return
	}
	logger.Info("AUTH password reset link sent uid=%d loc=%s", h.SignIn.ID(u), loc)
	h.Notice(w, r, ForgotPath, "check_email")
}
