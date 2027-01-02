package twofa

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/CarlSinclair/csuit-libs/authkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
)

// connectTTL is how long a session may connect Telegram after it gave its
// proof. Linking happens in another app, so the proof cannot come with it.
const connectTTL = 10 * time.Minute

// HasFactor reports whether anything better than email is in the list. Only
// then does connecting another method ask for a proof: with email alone there
// is nothing connected that a new method could get around.
func HasFactor(enabled []Method) bool { return len(ResetMethods(enabled)) > 0 }

// ConfirmConnect is Confirm for connecting another sign-in method. It passes
// when the account has no method besides email.
func (s *SignIn[U]) ConfirmConnect(r *http.Request, u U, tenant, code string) (errKey string) {
	prefs, enabled, err := s.Proof(r, u)
	if err != nil {
		logger.Error("AUTH connect methods lookup failed uid=%d err=%v", s.ID(u), err)
		return "system_error"
	}
	if !HasFactor(enabled) {
		return ""
	}
	return s.prove(r, &Step[U]{User: u, UserID: s.ID(u), Prefs: prefs, Enabled: enabled}, tenant, code, "connecting a method")
}

// ConnectGate lets a session connect Telegram only after it gave the proof the
// account needs.
type ConnectGate[U any] struct {
	SignIn *SignIn[U]
	Tenant func() string
	// Cookie is the name of the session cookie, already checked by the page's
	// sign-in middleware. The permission belongs to the session id in it, which
	// stays the same when the cookie is renewed.
	Cookie string
}

func (g ConnectGate[U]) key(r *http.Request, uid int64) string {
	c, err := r.Cookie(g.Cookie)
	if err != nil {
		return ""
	}
	claims, err := authkit.UnverifiedClaims(c.Value)
	if err != nil {
		logger.Warn("AUTH connect permission: unreadable session uid=%d err=%v", uid, err)
		return ""
	}
	sid, _ := claims["sid"].(string)
	if sid == "" {
		return ""
	}
	return "twofa:connect:" + g.Tenant() + ":" + strconv.FormatInt(uid, 10) + ":" + sid
}

// Open reports whether this session may connect Telegram now. A lookup that
// fails is logged and keeps it closed.
func (g ConnectGate[U]) Open(r *http.Request, u U) bool {
	uid := g.SignIn.ID(u)
	_, enabled, err := g.SignIn.Proof(r, u)
	if err != nil {
		logger.Error("AUTH connect methods lookup failed uid=%d err=%v", uid, err)
		return false
	}
	if !HasFactor(enabled) {
		return true
	}
	key := g.key(r, uid)
	if key == "" {
		return false
	}
	if redis.Client() == nil {
		logger.Error("AUTH connect permission unreadable uid=%d err=%v", uid, ErrNoRedis)
		return false
	}
	n, err := redis.Client().Exists(r.Context(), key).Result()
	if err != nil {
		logger.Error("AUTH connect permission unreadable uid=%d err=%v", uid, err)
		return false
	}
	return n == 1
}

// Unlock checks the proof and opens the gate for this session. The error keys
// are those of Confirm.
func (g ConnectGate[U]) Unlock(r *http.Request, u U, code string) (errKey string) {
	if key := g.SignIn.ConfirmConnect(r, u, g.Tenant(), code); key != "" {
		return key
	}
	uid := g.SignIn.ID(u)
	if err := g.remember(r, uid); err != nil {
		logger.Error("AUTH connect permission not saved uid=%d err=%v", uid, err)
		return "system_error"
	}
	return ""
}

func (g ConnectGate[U]) remember(r *http.Request, uid int64) error {
	key := g.key(r, uid)
	if key == "" {
		return fmt.Errorf("no %s session cookie", g.Cookie)
	}
	if redis.Client() == nil {
		return ErrNoRedis
	}
	return redis.Client().Set(r.Context(), key, "1", connectTTL).Err()
}
