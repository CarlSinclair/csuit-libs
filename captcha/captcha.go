// Package captcha is the app side of the hosted captcha: it relays the
// widget's two calls to the hosted service and asks the service whether a
// challenge was solved. It holds no challenge logic, no proof-of-work
// parameters and no solution checking; those stay on the hosted service, which
// also enforces the license key, the allowed origins and the usage limits.
// The service address is fixed; only the license key is configured. When the
// key is empty the client is inactive and the caller decides what that means
// (fail closed).
package captcha

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type keyFunc func() string

const Service = "https://cproof.top"

var cfg atomic.Pointer[keyFunc]

var client = &http.Client{Timeout: 8 * time.Second}

// SetTransport swaps the transport used to reach the hosted service and returns
// a function that restores the previous one. It exists so tests can point the
// relay at a fake service; production code never calls it.
func SetTransport(rt http.RoundTripper) (restore func()) {
	old := client.Transport
	client.Transport = rt
	return func() { client.Transport = old }
}

var ClientIP = func(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func UseKey(f func() string) {
	c := keyFunc(f)
	cfg.Store(&c)
}

func target() (string, string, bool) {
	p := cfg.Load()
	if p == nil {
		return "", "", false
	}
	key := strings.TrimSpace((*p)())
	return Service, key, key != ""
}

func Active() bool {
	_, _, ok := target()
	return ok
}

func request(ctx context.Context, method, base, key, path, rawQuery, contentType string, body io.Reader, clientIP string) (*http.Response, error) {
	u := base + path
	if rawQuery != "" {
		u += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("X-Captcha-Key", key)
	req.Header.Set("X-Captcha-Client-IP", clientIP)
	return client.Do(req)
}

func unavailable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(`{"unavailable":true}`))
}

func Proxy(w http.ResponseWriter, r *http.Request, step, ip string) {
	base, key, ok := target()
	if !ok {
		logger.Error("captcha: relay called while the hosted captcha key is not set step=%s", step)
		unavailable(w)
		return
	}
	var body io.Reader
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		body = io.LimitReader(r.Body, 1<<16)
	}
	resp, err := request(r.Context(), r.Method, base, key, "/api/widget/captcha/"+step, r.URL.RawQuery, r.Header.Get("Content-Type"), body, ip)
	if err != nil {
		logger.Error("captcha: hosted service unreachable base=%s step=%s loc=%s err=%v", base, step, logger.LocationFromRequest(r), err)
		unavailable(w)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		logger.Error("captcha: hosted service rejected our license key base=%s step=%s status=%d", base, step, resp.StatusCode)
		unavailable(w)
		return
	}
	for _, h := range []string{"Content-Type", "Retry-After", "Cache-Control"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if _, err := io.Copy(w, io.LimitReader(resp.Body, 1<<20)); err != nil {
		logger.Warn("captcha: relaying hosted response failed step=%s err=%v", step, err)
	}
}

func NewHandler(w http.ResponseWriter, r *http.Request)    { Proxy(w, r, "new", ClientIP(r)) }
func VerifyHandler(w http.ResponseWriter, r *http.Request) { Proxy(w, r, "verify", ClientIP(r)) }

func Verify(id, solution, powNonce, ip string, committed bool) (success, expired bool) {
	base, key, ok := target()
	if !ok {
		logger.Error("captcha: verify called while the hosted captcha key is not set")
		return false, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	c := "1"
	if !committed {
		c = "0"
	}
	form := url.Values{"captcha_id": {id}, "captcha_solution": {solution}, "pow_nonce": {powNonce}, "committed": {c}}
	resp, err := request(ctx, http.MethodPost, base, key, "/api/widget/captcha/verify", "", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), ip)
	if err != nil {
		logger.Error("captcha: hosted verify unreachable base=%s err=%v", base, err)
		return false, true
	}
	defer resp.Body.Close()
	var out struct {
		Success bool `json:"success"`
		Expired bool `json:"expired"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<10)).Decode(&out) != nil {
		logger.Error("captcha: hosted verify failed base=%s status=%d", base, resp.StatusCode)
		return false, true
	}
	return out.Success, out.Expired
}

func Solved(id string) bool {
	base, key, ok := target()
	if !ok {
		logger.Error("captcha: solved check called while the hosted captcha key is not set")
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	resp, err := request(ctx, http.MethodPost, base, key, "/api/captcha/check", "", "application/x-www-form-urlencoded", strings.NewReader(url.Values{"captcha_id": {id}}.Encode()), "")
	if err != nil {
		logger.Error("captcha: hosted check unreachable base=%s err=%v", base, err)
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		logger.Error("captcha: hosted check rejected base=%s status=%d", base, resp.StatusCode)
		return false
	}
	var out struct {
		Solved bool `json:"solved"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<10)).Decode(&out); err != nil {
		logger.Error("captcha: hosted check reply unreadable base=%s err=%v", base, err)
		return false
	}
	return out.Solved
}
