package apikit

import (
	"context"
	"github.com/CarlSinclair/csuit-libs/auditlog"
	"github.com/CarlSinclair/csuit-libs/geo"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
)

type HandlerFunc func(w http.ResponseWriter, r *http.Request, k *Key)

type Config struct {
	Store    Store
	Enabled  func() bool
	ClientIP func(*http.Request) string
	Location func(*http.Request) string
	// OnWrite stores the audit entry of a request that changed something.
	OnWrite          func(k *Key, r *http.Request, details map[string]any)
	DefaultRateLimit int
	RateWindow       time.Duration
	FailLimit        int
	FailWindow       time.Duration
}

// writeDetails is what the audit trail keeps of a request: the key by name, the
// method, the answer and the values before and after. The path is the entry's
// entity. It is nil for a request that changed nothing: a refused or failed
// one, a check that only reads, a repeated one. A request that failed after it
// had saved something is kept, because the change is real.
func writeDetails(k *Key, r *http.Request, scope string, status int) map[string]any {
	before, after, known := auditlog.Changes(r, nil)
	changed := len(before)+len(after) > 0
	if !changed && (known || status >= http.StatusBadRequest || strings.HasSuffix(scope, ":read")) {
		return nil
	}
	name := k.Label
	if name == "" {
		name = k.Prefix
	}
	d := map[string]any{"method": r.Method, "http": status}
	if k.Person == nil {
		d["api_key"] = name
	}
	if changed {
		d["before"], d["after"] = before, after
	}
	return d
}

type Authenticator struct {
	cfg    Config
	person func(w http.ResponseWriter, r *http.Request) (*Person, error)
}

type ctxKey struct{}

func New(cfg Config) *Authenticator {
	if cfg.DefaultRateLimit <= 0 {
		cfg.DefaultRateLimit = 120
	}
	if cfg.RateWindow <= 0 {
		cfg.RateWindow = time.Minute
	}
	if cfg.FailLimit <= 0 {
		cfg.FailLimit = 20
	}
	if cfg.FailWindow <= 0 {
		cfg.FailWindow = time.Minute
	}
	if cfg.ClientIP == nil {
		cfg.ClientIP = func(r *http.Request) string { return r.RemoteAddr }
	}
	if cfg.Location == nil {
		cfg.Location = geo.RequestLocation
	}
	return &Authenticator{cfg: cfg}
}

func FromContext(ctx context.Context) (*Key, bool) {
	k, ok := ctx.Value(ctxKey{}).(*Key)
	return k, ok
}

func BearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) < 8 || !strings.EqualFold(h[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(h[7:])
}

func (a *Authenticator) authFailed(w http.ResponseWriter, r *http.Request, code, message string) {
	ip := a.cfg.ClientIP(r)
	ok, retry, err := redis.Allow("apikit:authfail:"+ip, a.cfg.FailLimit, a.cfg.FailWindow)
	if err != nil {
		logger.Warn("apikit: auth failure limiter error loc=%s err=%v", logger.LocationFromRequest(r), err)
	}
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		WriteError(w, http.StatusTooManyRequests, "rate_limited", "too many failed authentication attempts")
		return
	}
	w.Header().Set("WWW-Authenticate", `Bearer realm="api"`)
	WriteError(w, http.StatusUnauthorized, code, message)
}

// bearerKey resolves the API key of a request. It answers the request itself
// when it returns nil.
func (a *Authenticator) bearerKey(w http.ResponseWriter, r *http.Request) *Key {
	if a.cfg.Enabled != nil && !a.cfg.Enabled() {
		WriteError(w, http.StatusForbidden, "api_not_enabled", "API access is not enabled for this account")
		return nil
	}
	raw := BearerToken(r)
	if raw == "" {
		a.authFailed(w, r, "unauthorized", "missing bearer token")
		return nil
	}
	k, err := a.cfg.Store.Lookup(r.Context(), HashToken(raw))
	if err != nil {
		WriteInternal(w, "key lookup", err)
		return nil
	}
	switch {
	case k == nil:
		a.authFailed(w, r, "invalid_key", "the API key is not valid")
		return nil
	case k.Revoked():
		a.authFailed(w, r, "key_revoked", "the API key was revoked")
		return nil
	case k.Expired(time.Now()):
		a.authFailed(w, r, "key_expired", "the API key has expired")
		return nil
	}
	return k
}

// admit checks the scope and the rate limit, and answers the request itself
// when it returns false.
func (a *Authenticator) admit(w http.ResponseWriter, r *http.Request, k *Key, scope string) bool {
	if !k.HasScope(scope) {
		WriteError(w, http.StatusForbidden, "insufficient_scope", "this key is missing the scope "+scope)
		return false
	}
	limit := k.RateLimit
	if limit <= 0 {
		limit = a.cfg.DefaultRateLimit
	}
	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
	ok, retry, rerr := redis.Allow("apikit:key:"+strconv.FormatInt(k.ID, 10), limit, a.cfg.RateWindow)
	if rerr != nil {
		logger.Warn("apikit: rate limiter error key_id=%d err=%v", k.ID, rerr)
	}
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		WriteError(w, http.StatusTooManyRequests, "rate_limited", "rate limit exceeded for this key")
		return false
	}
	return true
}

func (a *Authenticator) Wrap(scope string, h HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var k *Key
		if a.fromApp(r) {
			k = a.personKey(w, r)
		} else {
			k = a.bearerKey(w, r)
		}
		if k == nil || !a.admit(w, r, k, scope) {
			return
		}
		if k.Person == nil {
			if terr := a.cfg.Store.Touch(r.Context(), k.ID, a.cfg.Location(r), time.Now()); terr != nil {
				logger.Warn("apikit: touch failed key_id=%d err=%v", k.ID, terr)
			}
		}
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, k))
		rec := &statusRecorder{ResponseWriter: w}
		if a.cfg.OnWrite == nil || r.Method == http.MethodGet || r.Method == http.MethodHead {
			h(rec, r, k)
			return
		}
		r = auditlog.WithTrail(r)
		h(rec, r, k)
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		if d := writeDetails(k, r, scope, status); d != nil {
			a.cfg.OnWrite(k, r, d)
		}
	})
}

func (a *Authenticator) failureBudgetLeft(r *http.Request) bool {
	ip := a.cfg.ClientIP(r)
	ok, _, err := redis.Allow("apikit:authfail:"+ip, a.cfg.FailLimit, a.cfg.FailWindow)
	if err != nil {
		logger.Warn("apikit: auth failure limiter error loc=%s err=%v", logger.LocationFromRequest(r), err)
	}
	return ok
}

func (a *Authenticator) Principal(r *http.Request) *Key {
	if a.cfg.Enabled != nil && !a.cfg.Enabled() {
		return nil
	}
	raw := BearerToken(r)
	if raw == "" {
		return nil
	}
	k, err := a.cfg.Store.Lookup(r.Context(), HashToken(raw))
	if err != nil {
		logger.Warn("apikit: principal lookup failed err=%v", err)
		return nil
	}
	if k == nil || k.Revoked() || k.Expired(time.Now()) {
		a.failureBudgetLeft(r)
		return nil
	}
	return k
}
