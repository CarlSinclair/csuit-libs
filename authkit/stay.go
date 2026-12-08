package authkit

import (
	"bytes"
	"embed"
	"encoding/json"
	"html"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const StayCookieName = "stay_for"

func StayFromRequest(r *http.Request) time.Duration {
	c, err := r.Cookie(StayCookieName)
	if err != nil {
		return RefreshTokenDuration
	}
	ttl, _ := ParseStay(strings.TrimSpace(c.Value))
	return ttl
}

func StayKeyFromRequest(r *http.Request) string {
	return StayKey(StayFromRequest(r))
}

func ResolveStay(w http.ResponseWriter, r *http.Request) time.Duration {
	raw := requestedStay(r)
	if raw != "" {
		if ttl, ok := ParseStay(raw); ok {
			http.SetCookie(w, &http.Cookie{
				Name:     StayCookieName,
				Value:    raw,
				Path:     "/",
				Expires:  time.Now().Add(MaxRefreshDuration),
				MaxAge:   int(MaxRefreshDuration.Seconds()),
				HttpOnly: true,
				Secure:   true,
				SameSite: http.SameSiteLaxMode,
			})
			return ttl
		}
	}
	return StayFromRequest(r)
}

type StayChoice struct {
	Key      string
	LabelKey string
	Selected bool
}

func StayChoices(r *http.Request) []StayChoice {
	current := StayKeyFromRequest(r)
	out := make([]StayChoice, 0, len(StayOptions))
	for _, o := range StayOptions {
		out = append(out, StayChoice{Key: o.Key, LabelKey: "stay_" + o.Key, Selected: o.Key == current})
	}
	return out
}

//go:embed staystrings/*.json
var stayFS embed.FS

var (
	stayOnce sync.Once
	stayCat  = map[string]map[string]string{}
)

func loadStay() {
	entries, err := stayFS.ReadDir("staystrings")
	if err != nil {
		logger.Error("authkit: stay strings unreadable: %v", err)
		return
	}
	for _, e := range entries {
		raw, err := stayFS.ReadFile("staystrings/" + e.Name())
		if err != nil {
			logger.Error("authkit: stay strings %s unreadable: %v", e.Name(), err)
			continue
		}
		m := map[string]string{}
		if err := json.Unmarshal(raw, &m); err != nil {
			logger.Error("authkit: stay strings %s invalid: %v", e.Name(), err)
			continue
		}
		stayCat[strings.TrimSuffix(e.Name(), ".json")] = m
	}
}

// StayStrings is the shared wording of the stay-signed-in choice, for
// i18nkit.MergeShared.
func StayStrings(lang string) map[string]string {
	stayOnce.Do(loadStay)
	lang = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(lang, "_", "-")))
	if i := strings.Index(lang, "-"); i > 0 {
		lang = lang[:i]
	}
	m, ok := stayCat[lang]
	if !ok {
		m = stayCat["en"]
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// StaySelect renders the login form's "stay signed in for" choice. t resolves
// the keys stay_label and stay_<option>.
func StaySelect(r *http.Request, t func(key string) string) template.HTML {
	var b strings.Builder
	b.WriteString(`<div class="form-group stay-row"><label for="stay_select">`)
	b.WriteString(html.EscapeString(t("stay_label")))
	b.WriteString(`</label><select name="stay" id="stay_select">`)
	for _, c := range StayChoices(r) {
		b.WriteString(`<option value="` + html.EscapeString(c.Key) + `"`)
		if c.Selected {
			b.WriteString(` selected`)
		}
		b.WriteString(`>` + html.EscapeString(t(c.LabelKey)) + `</option>`)
	}
	b.WriteString(`</select></div><script src="/static/ui/ui-stay.js" defer></script>`)
	return template.HTML(b.String())
}

// StayCookieTTL returns the lifetime the user chose on the login page: the
// posted choice (form field or X-Stay header), else the remembered one. ok is
// false when the user has made no choice.
func StayCookieTTL(w http.ResponseWriter, r *http.Request) (time.Duration, bool) {
	if r == nil {
		return 0, false
	}
	raw := requestedStay(r)
	if raw == "" {
		if c, err := r.Cookie(StayCookieName); err == nil {
			return ParseStay(strings.TrimSpace(c.Value))
		}
		return 0, false
	}
	ttl, ok := ParseStay(raw)
	if !ok {
		return 0, false
	}
	ResolveStay(w, r)
	return ttl, true
}

func requestedStay(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("X-Stay")); v != "" {
		return v
	}
	if v := strings.TrimSpace(r.URL.Query().Get("stay")); v != "" {
		return v
	}
	if r.Method == http.MethodPost && r.Body != nil && strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		raw, err := io.ReadAll(io.LimitReader(r.Body, stayBodyLimit+1))
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), r.Body))
		if err != nil {
			logger.Warn("authkit: stay choice not read from the request body path=%s err=%v", r.URL.Path, err)
			return ""
		}
		if len(raw) > stayBodyLimit {
			return ""
		}
		vals, err := url.ParseQuery(string(raw))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(vals.Get("stay"))
	}
	return ""
}

const stayBodyLimit = 1 << 16

// StayRemember stores the lifetime chosen on the login page the moment any
// sign-in step carries it (X-Stay header, stay query or form field), so
// methods that finish in a later request (magic link, two-factor step, SSO
// callback) still use it.
func StayRemember(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if raw := requestedStay(r); raw != "" {
			if _, ok := ParseStay(raw); ok {
				if c, err := r.Cookie(StayCookieName); err != nil || c.Value != raw {
					ResolveStay(w, r)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
