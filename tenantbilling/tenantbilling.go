// Package tenantbilling is the tenant-side billing page for apps run under a
// controller. It shows the instance's subscription and lets the owner cancel,
// resume or pay, by asking the controller over the bootstrap socket; the
// controller identifies the instance by peer credentials.
package tenantbilling

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/ajaxkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantboot"
)

//go:embed locales/*.json
var localeFS embed.FS

//go:embed billing.css
var css []byte

type Options struct {
	App   string
	Brand string
	Home  string
	Allow func(w http.ResponseWriter, r *http.Request) bool
	Lang  func(r *http.Request) string
}

type Sub struct {
	Subscribed        bool   `json:"subscribed"`
	Plan              string `json:"plan"`
	Status            string `json:"status"`
	Amount            string `json:"amount"`
	PeriodEnd         string `json:"period_end"`
	CancelAtPeriodEnd bool   `json:"cancel_at_period_end"`
	PastDueSince      string `json:"past_due_since"`
	Card              string `json:"card"`
}

type view struct {
	Lang, Brand, Home, Msg, Err string
	Sub                         Sub
	T                           func(string) string
}

type service struct {
	o      Options
	client *http.Client
	strs   map[string]map[string]string
	tmpl   *template.Template
}

func Mount(mux *http.ServeMux, o Options) error {
	if o.App == "" || o.Allow == nil {
		return fmt.Errorf("tenantbilling: App and Allow are required")
	}
	if o.Lang == nil {
		o.Lang = acceptLang
	}
	s := &service{o: o, strs: map[string]map[string]string{}}
	entries, err := localeFS.ReadDir("locales")
	if err != nil {
		return fmt.Errorf("tenantbilling: locales: %w", err)
	}
	for _, e := range entries {
		raw, err := localeFS.ReadFile("locales/" + e.Name())
		if err != nil {
			return fmt.Errorf("tenantbilling: read %s: %w", e.Name(), err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("tenantbilling: parse %s: %w", e.Name(), err)
		}
		s.strs[strings.TrimSuffix(e.Name(), ".json")] = m
	}
	s.tmpl, err = template.New("billing").Parse(page)
	if err != nil {
		return fmt.Errorf("tenantbilling: template: %w", err)
	}
	sock := tenantboot.SocketPath(o.App)
	s.client = &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}}
	mux.HandleFunc("GET /billing", s.show)
	mux.Handle("POST /billing/{action}", ajaxkit.Middleware(ajaxkit.Options{})(http.HandlerFunc(s.act)))
	mux.HandleFunc("GET /billing/nav.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		lang := r.URL.Query().Get("lang")
		if lang == "" {
			lang = o.Lang(r)
		}
		if err := json.NewEncoder(w).Encode(map[string]string{"label": NavLabel(lang), "href": "/billing"}); err != nil {
			logger.Error("tenantbilling: write nav: %v", err)
		}
	})
	mux.HandleFunc("GET /billing/billing.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		if _, err := w.Write(css); err != nil {
			logger.Error("tenantbilling: write css: %v", err)
		}
	})
	return nil
}

func acceptLang(r *http.Request) string {
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if i := strings.IndexAny(tag, "-_"); i > 0 {
			tag = tag[:i]
		}
		if tag != "" {
			return tag
		}
	}
	return "en"
}

func (s *service) tr(lang, key string) string {
	if m := s.strs[lang]; m != nil {
		if v, ok := m[key]; ok {
			return v
		}
	}
	if v, ok := s.strs["en"][key]; ok {
		return v
	}
	return key
}

func (s *service) fetch() (Sub, error) {
	var sub Sub
	resp, err := s.client.Get("http://controller/subscription")
	if err != nil {
		return sub, fmt.Errorf("subscription request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return sub, fmt.Errorf("subscription read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return sub, fmt.Errorf("subscription refused: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, &sub); err != nil {
		return sub, fmt.Errorf("subscription decode: %w", err)
	}
	return sub, nil
}

func (s *service) render(w http.ResponseWriter, r *http.Request, status int, v view) {
	v.Lang = s.o.Lang(r)
	if s.strs[v.Lang] == nil {
		v.Lang = "en"
	}
	v.Brand, v.Home = s.o.Brand, s.o.Home
	v.T = func(k string) string { return s.tr(v.Lang, k) }
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self' data:; font-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(status)
	if err := s.tmpl.Execute(w, v); err != nil {
		logger.Error("tenantbilling %s: render: %v", s.o.App, err)
	}
}

func (s *service) show(w http.ResponseWriter, r *http.Request) {
	if !s.o.Allow(w, r) {
		return
	}
	v := view{Msg: r.URL.Query().Get("done")}
	if r.URL.Query().Get("err") != "" {
		v.Err = "billing.error"
	}
	sub, err := s.fetch()
	if err != nil {
		logger.Error("tenantbilling %s: %v", s.o.App, err)
		v.Err = "billing.unavailable"
		s.render(w, r, http.StatusBadGateway, v)
		return
	}
	v.Sub = sub
	s.render(w, r, http.StatusOK, v)
}

func (s *service) sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return false
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

func (s *service) act(w http.ResponseWriter, r *http.Request) {
	if !s.o.Allow(w, r) {
		return
	}
	action := r.PathValue("action")
	if action != "cancel" && action != "resume" && action != "pay" {
		http.NotFound(w, r)
		return
	}
	if !s.sameOrigin(r) {
		logger.Warn("tenantbilling %s: cross-origin %s refused", s.o.App, action)
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	resp, err := s.client.Post("http://controller/subscription/"+action, "application/json", strings.NewReader("{}"))
	if err != nil {
		logger.Error("tenantbilling %s: %s request: %v", s.o.App, action, err)
		http.Redirect(w, r, "/billing?err=1", http.StatusSeeOther)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		logger.Error("tenantbilling %s: %s refused: %s: %s", s.o.App, action, resp.Status, strings.TrimSpace(string(body)))
		http.Redirect(w, r, "/billing?err=1", http.StatusSeeOther)
		return
	}
	if action == "pay" {
		var out struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(body, &out); err != nil || !strings.HasPrefix(out.URL, "https://") {
			logger.Error("tenantbilling %s: pay reply unusable: %v body=%s", s.o.App, err, strings.TrimSpace(string(body)))
			http.Redirect(w, r, "/billing?err=1", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, out.URL, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/billing?done="+action, http.StatusSeeOther)
}

const page = `<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{call .T "billing.title"}} - {{.Brand}}</title><link rel="stylesheet" href="/static/ui/ui-tokens.css"><link rel="stylesheet" href="/static/ui/ui-shell.css"><link rel="stylesheet" href="/billing/billing.css"><script src="/static/ui/ui-shell.js" defer></script></head>
<body data-ajax="on" data-err="{{call .T "billing.error"}}"><main class="tb-card">
<h1>{{call .T "billing.title"}}</h1>
{{if .Err}}<p class="tb-alert" role="alert">{{call .T .Err}}</p>{{end}}
{{if eq .Msg "cancel"}}<p class="tb-note">{{call .T "billing.done_cancel"}}</p>{{end}}
{{if eq .Msg "resume"}}<p class="tb-note">{{call .T "billing.done_resume"}}</p>{{end}}
{{if .Sub.Subscribed}}
<dl class="tb-list">
<dt>{{call .T "billing.plan"}}</dt><dd>{{.Sub.Plan}}</dd>
<dt>{{call .T "billing.price"}}</dt><dd>{{.Sub.Amount}}</dd>
<dt>{{call .T "billing.status"}}</dt><dd>{{if eq .Sub.Status "active"}}{{call .T "billing.status_active"}}{{else if eq .Sub.Status "past_due"}}{{call .T "billing.status_past_due"}}{{else}}{{call .T "billing.status_ended"}}{{end}}</dd>
{{if .Sub.PeriodEnd}}<dt>{{if .Sub.CancelAtPeriodEnd}}{{call .T "billing.ends"}}{{else}}{{call .T "billing.renews"}}{{end}}</dt><dd>{{.Sub.PeriodEnd}}</dd>{{end}}
{{if .Sub.Card}}<dt>{{call .T "billing.card"}}</dt><dd>{{.Sub.Card}}</dd>{{end}}
</dl>
{{if eq .Sub.Status "past_due"}}<p class="tb-alert">{{call .T "billing.past_due_note"}}</p>{{end}}
<div class="tb-actions">
<form method="post" data-swap action="/billing/pay"><button class="tb-btn" type="submit">{{call .T "billing.pay"}}</button></form>
{{if or (eq .Sub.Status "active") (eq .Sub.Status "past_due")}}{{if .Sub.CancelAtPeriodEnd}}<form method="post" data-swap action="/billing/resume"><button class="tb-btn" type="submit">{{call .T "billing.resume"}}</button></form>{{else}}<form method="post" data-swap action="/billing/cancel"><button class="tb-btn tb-danger" type="submit">{{call .T "billing.cancel"}}</button></form>{{end}}{{end}}
</div>
{{else if not .Err}}<p class="tb-note">{{call .T "billing.none"}}</p>{{end}}
{{if .Home}}<p><a class="tb-link" href="{{.Home}}">{{call .T "billing.back"}}</a></p>{{end}}
</main></body></html>`

var (
	navOnce sync.Once
	navStrs map[string]map[string]string
)

func NavLabel(lang string) string {
	if tenantboot.Current() == nil {
		return ""
	}
	navOnce.Do(func() {
		navStrs = map[string]map[string]string{}
		entries, err := localeFS.ReadDir("locales")
		if err != nil {
			logger.Error("tenantbilling: nav locales: %v", err)
			return
		}
		for _, e := range entries {
			raw, err := localeFS.ReadFile("locales/" + e.Name())
			if err != nil {
				logger.Error("tenantbilling: nav read %s: %v", e.Name(), err)
				continue
			}
			m := map[string]string{}
			if err := json.Unmarshal(raw, &m); err != nil {
				logger.Error("tenantbilling: nav parse %s: %v", e.Name(), err)
				continue
			}
			navStrs[strings.TrimSuffix(e.Name(), ".json")] = m
		}
	})
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	if v := navStrs[strings.ToLower(lang)]["billing.nav"]; v != "" {
		return v
	}
	return navStrs["en"]["billing.nav"]
}
