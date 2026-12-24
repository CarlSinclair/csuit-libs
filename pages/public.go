package pages

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantboot"
)

type PrivacyOptions struct {
	// App names the hub whose bootstrap socket serves the platform policy.
	App   string
	Brand string
	Lang  func(*http.Request) string
	// Local is the product's own legal store; a "privacy" page there wins.
	Local *Store
	// Files holds privacy/<lang>.md for a product that has no hub to ask.
	Files fs.FS
}

func filePrivacy(files fs.FS, lang string) (Resolved, error) {
	lang, _, _ = strings.Cut(strings.ToLower(lang), "-")
	raw, err := fs.ReadFile(files, "privacy/"+lang+".md")
	if err != nil {
		lang = "en"
		if raw, err = fs.ReadFile(files, "privacy/en.md"); err != nil {
			return Resolved{}, err
		}
	}
	title, body, ok := strings.Cut(strings.TrimSpace(string(raw)), "\n")
	if !ok || !strings.HasPrefix(title, "# ") {
		return Resolved{}, fmt.Errorf("privacy/%s.md has no title line", lang)
	}
	return Resolved{Title: strings.TrimPrefix(title, "# "), Body: strings.TrimSpace(body), Lang: lang}, nil
}

var privacyTmpl = template.Must(template.New("privacy").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}} - {{.Brand}}</title><link rel="stylesheet" href="/static/ui/ui-tokens.css"><link rel="stylesheet" href="/static/ui/ui-components.css"></head>
<body><main class="container"><div class="card"><h1>{{.Title}}</h1>{{.BodyHTML}}</div></main></body></html>`))

const platformPrivacyTTL = 5 * time.Minute

type cachedPrivacy struct {
	page Resolved
	at   time.Time
}

var (
	platformPrivacyMu    sync.Mutex
	platformPrivacyCache = map[string]cachedPrivacy{}
)

// PlatformPrivacy is the platform's privacy policy, which the controller on
// socketPath keeps. When the controller cannot be asked, the last copy is served.
func PlatformPrivacy(socketPath, lang string) (Resolved, error) {
	lang = strings.ToLower(strings.TrimSpace(lang))
	key := socketPath + "\x00" + lang
	platformPrivacyMu.Lock()
	hit, ok := platformPrivacyCache[key]
	platformPrivacyMu.Unlock()
	if ok && time.Since(hit.at) < platformPrivacyTTL {
		return hit.page, nil
	}
	page, err := fetchPlatformPrivacy(socketPath, lang)
	if err != nil {
		if ok {
			logger.Error("pages: platform privacy refresh failed, serving the cached copy lang=%q err=%v", lang, err)
			return hit.page, nil
		}
		return Resolved{}, err
	}
	platformPrivacyMu.Lock()
	platformPrivacyCache[key] = cachedPrivacy{page: page, at: time.Now()}
	platformPrivacyMu.Unlock()
	return page, nil
}

func fetchPlatformPrivacy(socketPath, lang string) (Resolved, error) {
	var out struct {
		OK          bool   `json:"ok"`
		Title       string `json:"title"`
		Body        string `json:"body"`
		Lang        string `json:"lang"`
		UpdatedAt   string `json:"updated_at"`
		ShowUpdated bool   `json:"show_updated"`
	}
	if err := tenantboot.PostJSON(socketPath, "/self/privacy", map[string]string{"lang": lang}, &out); err != nil {
		return Resolved{}, err
	}
	if !out.OK {
		return Resolved{}, errors.New("controller has no platform privacy page")
	}
	return Resolved{Title: out.Title, Body: out.Body, Lang: out.Lang, UpdatedAt: out.UpdatedAt, ShowUpdated: out.ShowUpdated}, nil
}

// ServePrivacy answers GET /privacy with the product's own "privacy" legal page
// when it has one, and the platform policy otherwise.
func ServePrivacy(w http.ResponseWriter, r *http.Request, o PrivacyOptions) {
	lang := "en"
	if o.Lang != nil {
		lang = o.Lang(r)
	}
	var res Resolved
	found := false
	if o.Local != nil {
		if res, found = o.Local.Resolve("privacy"); found {
			res = PreferLang(res, lang, o.Local.Resolve)
		}
	}
	if !found {
		var err error
		if o.Files != nil {
			res, err = filePrivacy(o.Files, lang)
		} else {
			res, err = PlatformPrivacy(tenantboot.SocketPath(o.App), lang)
		}
		if err != nil {
			logger.Error("pages: privacy page unavailable app=%s lang=%q host=%q err=%v", o.App, lang, r.Host, err)
			http.Error(w, "privacy policy temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	var buf bytes.Buffer
	if err := privacyTmpl.Execute(&buf, map[string]any{"Lang": res.Lang, "Title": res.Title, "Brand": o.Brand, "BodyHTML": SafeHTML(res.Body)}); err != nil {
		logger.Error("pages: privacy render app=%s err=%v", o.App, err)
		http.Error(w, "privacy policy temporarily unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := w.Write(buf.Bytes()); err != nil {
		logger.Warn("pages: privacy write app=%s err=%v", o.App, err)
	}
}
