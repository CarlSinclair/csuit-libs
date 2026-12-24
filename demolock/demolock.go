package demolock

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/CarlSinclair/csuit-libs/flashkit"
	"github.com/CarlSinclair/csuit-libs/logger"
)

const FlashKey = "demo.settings_locked"

type Guard struct {
	App      string
	IsDemo   func() bool
	Prefixes []string
	Exempt   func(r *http.Request) bool
	Message  func(r *http.Request) string
}

func (g *Guard) blocked(r *http.Request) bool {
	if g == nil || g.IsDemo == nil || !g.IsDemo() {
		return false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	if g.Exempt != nil && g.Exempt(r) {
		return false
	}
	for _, p := range g.Prefixes {
		if r.URL.Path == p || strings.HasPrefix(r.URL.Path, strings.TrimSuffix(p, "/")+"/") {
			return true
		}
	}
	return false
}

func wantsJSON(r *http.Request) bool {
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		return true
	}
	if strings.EqualFold(r.Header.Get("X-Requested-With"), "XMLHttpRequest") {
		return true
	}
	return strings.Contains(r.Header.Get("Content-Type"), "application/json")
}

func backTo(r *http.Request) string {
	if ref := r.Header.Get("Referer"); ref != "" {
		if u, err := url.Parse(ref); err == nil && u.Host == r.Host && strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(u.Path, "//") {
			return u.RequestURI()
		}
	}
	return "/"
}

func (g *Guard) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.blocked(r) {
			next.ServeHTTP(w, r)
			return
		}
		msg := "This setting is locked in the demo."
		if g.Message != nil {
			if m := g.Message(r); m != "" {
				msg = m
			}
		}
		logger.Warn("%s demo lock: refused %s %s", g.App, r.Method, r.URL.Path)
		if wantsJSON(r) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			if err := json.NewEncoder(w).Encode(map[string]string{"error": msg, "code": "demo_locked"}); err != nil {
				logger.Error("%s demo lock: write response path=%s: %v", g.App, r.URL.Path, err)
			}
			return
		}
		flashkit.Set(w, "error", FlashKey)
		http.Redirect(w, r, backTo(r), http.StatusSeeOther)
	})
}
