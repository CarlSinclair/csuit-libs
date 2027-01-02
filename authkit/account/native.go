package account

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/redis"
	"github.com/CarlSinclair/csuit-libs/twofa"
	goredis "github.com/redis/go-redis/v9"
)

// Token clients (the mobile apps) use the same sessions, second factor and
// account rules as the browser. They hold the session token themselves and send
// it as "Authorization: Bearer"; a host turns that into a request the rest of
// the kit understands with FromToken. The lifetime follows the X-Stay header.

// Grant is the outcome of a token sign-in: either Session, or Step when a
// second factor is still open. StepMethods lists what may finish the step.
type Grant struct {
	Session     string
	Step        string
	StepMethods []twofa.Method
}

// sink collects the cookies a sign-in sets instead of sending them.
type sink struct{ h http.Header }

func (s *sink) Header() http.Header         { return s.h }
func (s *sink) Write(b []byte) (int, error) { return len(b), nil }
func (s *sink) WriteHeader(int)             {}

func (s *sink) cookie(name string) string {
	value := ""
	for _, c := range (&http.Response{Header: s.h}).Cookies() {
		if c.Name == name && c.MaxAge >= 0 {
			value = c.Value
		}
	}
	return value
}

func withCookie(r *http.Request, name, value string) *http.Request {
	c := r.Clone(r.Context())
	c.Header.Del("Cookie")
	if value != "" {
		c.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	return c
}

// BearerToken returns the token of an Authorization: Bearer header, or "".
func BearerToken(r *http.Request) string {
	scheme, token, ok := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// FromToken returns r carrying the session token as its only cookie, so that
// Current, SIDFrom, Confirm and Logout work for a token client.
func (k *Kit) FromToken(r *http.Request, token string) *http.Request {
	return withCookie(r, k.cfg.Prefix, token)
}

// SignInToken is SignIn for a token client.
func (k *Kit) SignInToken(r *http.Request, s Subject, via twofa.Via) (Grant, error) {
	out := &sink{h: http.Header{}}
	if _, err := k.SignIn(out, withCookie(r, "", ""), s, via); err != nil {
		return Grant{}, err
	}
	if token := out.cookie(k.cfg.Prefix); token != "" {
		return Grant{Session: token}, nil
	}
	step := out.cookie(k.cookie("mfa"))
	if step == "" {
		return Grant{}, fmt.Errorf("%s sign-in for %d returned neither a session nor a step", k.cfg.Name, s.ID)
	}
	return k.stepGrant(r, step)
}

func (k *Kit) stepGrant(r *http.Request, step string) (Grant, error) {
	st, code := k.Step(withCookie(r, k.cookie("mfa"), step))
	if st == nil {
		return Grant{}, refuse(code)
	}
	g := Grant{Step: step}
	for _, m := range []twofa.Method{twofa.MethodTOTP, twofa.MethodPassword, twofa.MethodPasskey, twofa.MethodTelegram, twofa.MethodEmail} {
		if st.Open(m) {
			g.StepMethods = append(g.StepMethods, m)
		}
	}
	return g, nil
}

// PasswordToken signs in with an address and password. A refusal has the key
// too_many or invalid_login.
func (k *Kit) PasswordToken(r *http.Request, email, password string) (Grant, error) {
	email = normalizeEmail(email)
	if !k.allowLogin(r, email) {
		return Grant{}, refuse("too_many")
	}
	s, err := k.passwordSubject(r, email, password)
	if err != nil {
		return Grant{}, err
	}
	return k.SignInToken(r, s, twofa.ViaPassword)
}

// StepToken answers an open step with an authenticator or recovery code. The
// grant has Step again when the account requires another method. A refusal has
// the key session_expired, step_method, too_many or invalid_code.
func (k *Kit) StepToken(r *http.Request, step, code string) (Grant, error) {
	st, key := k.Step(withCookie(r, k.cookie("mfa"), step))
	if st == nil {
		return Grant{}, refuse(key)
	}
	if !st.Open(twofa.MethodTOTP) {
		return Grant{}, refuse("step_method")
	}
	if key := k.step.CheckCode(r, st, code); key != "" {
		return Grant{}, refuse(stepFlash(key))
	}
	complete, err := st.Finish(twofa.MethodTOTP)
	if err != nil {
		return Grant{}, fmt.Errorf("2fa step could not record totp for %d: %w", st.UserID, err)
	}
	if !complete {
		return k.stepGrant(r, step)
	}
	out := &sink{h: http.Header{}}
	if err := k.Issue(out, withCookie(r, "", ""), *st.User); err != nil {
		return Grant{}, err
	}
	token := out.cookie(k.cfg.Prefix)
	if token == "" {
		return Grant{}, fmt.Errorf("%s 2fa for %d issued no session", k.cfg.Name, st.UserID)
	}
	k.audit(r, st.UserID, "2fa_ok method="+string(twofa.MethodTOTP))
	return Grant{Session: token}, nil
}

// RefreshToken checks a session token and returns the one to use from now on,
// which differs when the old one was due for rotation. ok is false when the
// session has ended.
func (k *Kit) RefreshToken(r *http.Request, token string) (fresh string, ok bool, err error) {
	out := &sink{h: http.Header{}}
	cur, err := k.Current(out, k.FromToken(r, token))
	if err != nil || cur == nil {
		return "", false, err
	}
	if next := out.cookie(k.cfg.Prefix); next != "" {
		return next, true, nil
	}
	return token, true, nil
}

// RevokeSession ends one session.
func (k *Kit) RevokeSession(ctx context.Context, id int64, sid string) error {
	return k.sessions.Revoke(ctx, id, sid)
}

// ConfirmWith is the check the account page makes before a protected change,
// for clients that do not post a form: the password when the account has one,
// and a second factor by the same rule as the page. With an authenticator that
// is code. Otherwise it is an approval in Telegram or, when nothing better is
// connected, the emailed link: the first call sends it and is refused with
// confirm_telegram or confirm_email, and the same session succeeds once it was
// approved. confirm_web means the person's methods only work on the website (a
// passkey, or several methods at once). r must carry the session (see
// FromToken). Other refusals are auth_failed, too_many, telegram_failed and
// email_failed.
func (k *Kit) ConfirmWith(r *http.Request, id int64, password, code string) error {
	a, err := k.row(id)
	if err != nil {
		return err
	}
	prefs, enabled, err := k.lookupMethods(a, r)
	if err != nil {
		return failed("system_error", fmt.Errorf("methods of %d: %w", a.ID, err))
	}
	sid := k.SIDFrom(r)
	need := nativeProof(prefs, enabled)
	waiting := false
	if sid != "" && (need == twofa.MethodTelegram || need == twofa.MethodEmail) {
		if waiting, err = k.claimProof(a.ID, sid, need); err != nil {
			return failed("system_error", err)
		}
	}
	c := r.Clone(r.Context())
	c.Form = map[string][]string{"password": {password}, "totp_code": {code}}
	c.PostForm = c.Form
	switch k.checkConfirmation(c, a, false) {
	case confirmOK:
		return nil
	case confirmLimited:
		return refuse("too_many")
	case confirmBroken:
		return failed("system_error", errors.New("second-factor proof unavailable"))
	case confirmNoProof:
		switch {
		case need == twofa.MethodPasskey:
			return refuse("confirm_web")
		case need == twofa.MethodTelegram && sid != "":
			if waiting {
				return refuse("confirm_telegram")
			}
			return k.requestTelegramProof(r, a, sid)
		case need == twofa.MethodEmail && sid != "":
			return k.requestEmailProof(r, a, sid)
		}
	}
	return refuse("auth_failed")
}

// nativeProof picks the one method a client without the website's dialog is
// asked for. A passkey stands for everything only the website can do.
func nativeProof(p twofa.Prefs, enabled []twofa.Method) twofa.Method {
	methods := p.ProofMethods(enabled)
	if p.All && len(methods) > 1 {
		return twofa.MethodPasskey
	}
	for _, want := range []twofa.Method{twofa.MethodTOTP, twofa.MethodTelegram, twofa.MethodPasskey} {
		if slices.Contains(methods, want) {
			return want
		}
	}
	return twofa.MethodEmail
}

const nativeProofTTL = 10 * time.Minute

func (k *Kit) proofKey(sid string, m twofa.Method) string {
	return k.cfg.Prefix + ":confirm-" + string(m) + ":" + sid
}

// rememberProof keeps, for this session, how to find the answer to the approval
// it was sent.
func (k *Kit) rememberProof(r *http.Request, id int64, sid string, m twofa.Method, token, secret string) error {
	if err := redis.Client().Set(r.Context(), k.proofKey(sid, m), token+":"+secret, nativeProofTTL).Err(); err != nil {
		return failed("system_error", fmt.Errorf("remember the %s confirmation of %d: %w", m, id, err))
	}
	return refuse("confirm_" + string(m))
}

func (k *Kit) requestEmailProof(r *http.Request, a row, sid string) error {
	token, secret, err := k.sendEmailLink(r, a)
	if errors.Is(err, twofa.ErrEmailCooldown) {
		return refuse("confirm_email")
	}
	if err != nil {
		return failed("email_failed", err)
	}
	return k.rememberProof(r, a.ID, sid, twofa.MethodEmail, token, secret)
}

func (k *Kit) requestTelegramProof(r *http.Request, a row, sid string) error {
	token, secret, err := k.startTelegramApproval(r, a)
	if err != nil {
		return failed("telegram_failed", fmt.Errorf("send the Telegram confirmation of %d: %w", a.ID, err))
	}
	return k.rememberProof(r, a.ID, sid, twofa.MethodTelegram, token, secret)
}

// claimProof turns an approval given to this session into the proof the
// confirmation looks for. waiting means one was sent and is not answered yet.
func (k *Kit) claimProof(id int64, sid string, m twofa.Method) (waiting bool, err error) {
	if redis.Client() == nil {
		return false, twofa.ErrNoRedis
	}
	key := k.proofKey(sid, m)
	stored, err := redis.Client().Get(redis.Ctx, key).Result()
	if errors.Is(err, goredis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the %s confirmation of %d: %w", m, id, err)
	}
	token, secret, _ := strings.Cut(stored, ":")
	status, approvedBy, method := twofa.PollApprovalMethod(token, secret)
	if status == "pending" {
		return true, nil
	}
	if err := redis.Client().Del(redis.Ctx, key).Err(); err != nil {
		return false, fmt.Errorf("clear the %s confirmation of %d: %w", m, id, err)
	}
	if status != "approved" || approvedBy != id {
		return false, nil
	}
	return false, twofa.MarkReauth(k.cfg.Prefix, id, method)
}

// ChangePassword sets the password and ends every session except keepSID.
func (k *Kit) ChangePassword(r *http.Request, id int64, password, keepSID string) error {
	a, err := k.row(id)
	if err != nil {
		return err
	}
	return k.changePassword(r, a, password, keepSID)
}

// BeginTOTP starts authenticator enrolment and returns the secret and its QR
// code as a data URL.
func (k *Kit) BeginTOTP(id int64) (secret, qr string, err error) {
	a, err := k.row(id)
	if err != nil {
		return "", "", err
	}
	if secret, err = k.beginTOTP(a); err != nil {
		return "", "", err
	}
	if qr, err = twofa.QRDataURL(k.cfg.Name, secret, a.Email); err != nil {
		return "", "", fmt.Errorf("TOTP QR for %d: %w", id, err)
	}
	return secret, qr, nil
}

// EnableTOTP finishes enrolment and returns the recovery codes. Call
// ConfirmWith first.
func (k *Kit) EnableTOTP(r *http.Request, id int64, code string) ([]string, error) {
	a, err := k.row(id)
	if err != nil {
		return nil, err
	}
	return k.enableTOTP(r, a, code, func() bool { return true })
}

// DisableTOTP turns the authenticator off. Call ConfirmWith first.
func (k *Kit) DisableTOTP(r *http.Request, id int64) error {
	a, err := k.row(id)
	if err != nil {
		return err
	}
	return k.disableTOTP(r, a)
}

// RequestEmailChange emails a confirmation link to the new address. The old
// one stays in use until the link is opened. Call ConfirmWith first.
func (k *Kit) RequestEmailChange(r *http.Request, id int64, next string) error {
	a, err := k.row(id)
	if err != nil {
		return err
	}
	return k.startEmailChange(r, a, next)
}
