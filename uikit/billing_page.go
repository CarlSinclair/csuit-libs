package uikit

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/CarlSinclair/csuit-libs/currency"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantboot"
	"github.com/CarlSinclair/csuit-libs/tenantself"
)

type BillingMountOptions struct {
	App    string
	Brand  string
	Home   string
	Allow  func(w http.ResponseWriter, r *http.Request) bool
	Lang   func(r *http.Request) string
	Money  MoneyFunc
	Render func(w http.ResponseWriter, r *http.Request, v BillingView)
	Spa    string
	Label  func(r *http.Request, key string) string
	Hint   func(r *http.Request, featureKey string) string
	// Warn, when set, returns what moving to a plan with these caps would
	// delete, or nil when nothing would be lost.
	Warn func(r *http.Request, limits map[string]int) *BillingWarning
}

type BillingView struct {
	Lang      string
	Title     string
	Brand     string
	Home      string
	Back      string
	Flash     string
	FlashKind string
	Body      template.HTML
	Status    int
}

const billingFlashCookie = "billing_flash"

const billingStandalone = `<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}} - {{.Brand}}</title><link rel="stylesheet" href="/static/ui/ui-tokens.css"><link rel="stylesheet" href="/static/ui/ui-shell.css"><link rel="stylesheet" href="/static/ui/ui-components.css"><script src="/static/ui/ui-shell.js" defer></script><script src="/static/ui/ui-dialogs.js" defer></script></head>
<body class="billing-standalone"><main class="billing-standalone-main"><h1>{{.Title}}</h1>
{{if .Flash}}<p class="alert {{if eq .FlashKind "error"}}alert-error{{else}}alert-success{{end}}" role="alert">{{.Flash}}</p>{{end}}
{{.Head}}{{.Invoices}}
{{if .Home}}<p><a href="{{.Home}}">{{.Back}}</a></p>{{end}}
</main></body></html>`

var billingStandaloneTmpl = template.Must(template.New("billing_standalone").Parse(billingStandalone))

func billingSameOrigin(r *http.Request) bool {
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

func billingLang(r *http.Request) string {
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

func MountBilling(mux *http.ServeMux, o BillingMountOptions) error {
	if o.App == "" || o.Allow == nil {
		return fmt.Errorf("uikit billing: App and Allow are required")
	}
	if o.Money == nil {
		o.Money = func(cents int, cur string) string { return currency.Format(int64(cents), cur) }
	}
	if o.Lang == nil {
		o.Lang = billingLang
	}
	hooks := BillingHooks{
		Money: o.Money,
		Lang:  o.Lang,
		Warn:  o.Warn,
		Flash: func(w http.ResponseWriter, r *http.Request, kind, text string) {
			http.SetCookie(w, &http.Cookie{Name: billingFlashCookie, Value: url.QueryEscape(kind + "|" + text), Path: "/billing", MaxAge: 60, HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
		},
	}
	warn := func(r *http.Request, p *BillingPage) {
		if o.Warn == nil {
			return
		}
		if p.Pending != nil {
			p.Pending.Warning = o.Warn(r, p.Pending.Limits)
		}
		if p.Preview != nil && !p.Preview.Unchanged {
			p.Preview.Warning = o.Warn(r, p.Preview.Limits)
		}
	}
	moduleLabel := func(r *http.Request) func(m tenantself.Module) string {
		return func(m tenantself.Module) string {
			for _, key := range []string{m.LabelKey, m.Key} {
				if o.Label == nil || key == "" {
					continue
				}
				if s := o.Label(r, key); s != "" && s != key {
					return s
				}
			}
			return ""
		}
	}
	load := func(r *http.Request, lang string) BillingPage {
		p := BillingPage{Lang: lang, ModuleLabel: moduleLabel(r)}
		LoadBilling(&p, o.Money)
		return p
	}
	mux.HandleFunc("GET /billing/fragment", func(w http.ResponseWriter, r *http.Request) {
		if !o.Allow(w, r) {
			return
		}
		lang := o.Lang(r)
		p := load(r, lang)
		warn(r, &p)
		out := map[string]any{"title": BillingText(lang, "billing.title"), "html": string(RenderBilling(p) + RenderBillingModules(p) + RenderBillingInvoices(p)), "loadError": p.LoadError}
		if c, err := r.Cookie(billingFlashCookie); err == nil {
			raw, uerr := url.QueryUnescape(c.Value)
			if uerr != nil {
				logger.Warn("uikit billing %s: flash cookie unreadable: %v", o.App, uerr)
			}
			kind, text, _ := strings.Cut(raw, "|")
			out["flashKind"], out["flash"] = kind, text
			http.SetCookie(w, &http.Cookie{Name: billingFlashCookie, Value: "", Path: "/billing", MaxAge: -1})
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(w).Encode(out); err != nil {
			logger.Error("uikit billing %s: write fragment: %v", o.App, err)
		}
	})
	serveBilling := func(w http.ResponseWriter, r *http.Request, preview *BillingPreview) {
		lang := o.Lang(r)
		p := load(r, lang)
		p.Preview = preview
		p.namePreviewModules()
		warn(r, &p)
		view := map[string]any{"Lang": lang, "Title": BillingText(lang, "billing.title"), "Brand": o.Brand, "Home": o.Home, "Back": BillingText(lang, "billing.preview_back"), "Head": RenderBilling(p) + RenderBillingModules(p), "Invoices": RenderBillingInvoices(p)}
		if c, err := r.Cookie(billingFlashCookie); err == nil {
			raw, uerr := url.QueryUnescape(c.Value)
			if uerr != nil {
				logger.Warn("uikit billing %s: flash cookie unreadable: %v", o.App, uerr)
			}
			kind, text, _ := strings.Cut(raw, "|")
			view["FlashKind"], view["Flash"] = kind, text
			http.SetCookie(w, &http.Cookie{Name: billingFlashCookie, Value: "", Path: "/billing", MaxAge: -1})
		}
		status := http.StatusOK
		if p.LoadError {
			status = http.StatusBadGateway
		}
		if o.Render != nil {
			bv := BillingView{Lang: lang, Title: BillingText(lang, "billing.title"), Brand: o.Brand, Home: o.Home, Back: BillingText(lang, "billing.preview_back"), Body: RenderBilling(p) + RenderBillingModules(p) + RenderBillingInvoices(p), Status: status}
			bv.Flash, _ = view["Flash"].(string)
			bv.FlashKind, _ = view["FlashKind"].(string)
			o.Render(w, r, bv)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self' data:; font-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.WriteHeader(status)
		if err := billingStandaloneTmpl.Execute(w, view); err != nil {
			logger.Error("uikit billing %s: render failed: %v", o.App, err)
		}
	}
	mux.HandleFunc("GET /billing", func(w http.ResponseWriter, r *http.Request) {
		if !o.Allow(w, r) {
			return
		}
		if o.Spa != "" {
			http.Redirect(w, r, o.Spa, http.StatusSeeOther)
			return
		}
		serveBilling(w, r, nil)
	})
	hooks.Show = func(w http.ResponseWriter, r *http.Request, p *BillingPreview) { serveBilling(w, r, p) }
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !o.Allow(w, r) {
				return
			}
			if !billingSameOrigin(r) {
				logger.Warn("uikit billing %s: cross-origin %s refused", o.App, r.URL.Path)
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			h(w, r)
		}
	}
	var info func(r *http.Request, key string) (string, []Demo)
	if o.Hint != nil {
		info = func(r *http.Request, key string) (string, []Demo) { return o.Hint(r, key), nil }
	}
	if err := MountUpsell(mux, UpsellMountOptions{App: o.App, Brand: o.Brand, Home: o.Home, Allow: o.Allow, Lang: o.Lang, Money: o.Money, Label: o.Label, Info: info, Render: o.Render}); err != nil {
		return err
	}
	mux.HandleFunc("POST /billing/change-preview", guard(hooks.ChangePreview))
	mux.HandleFunc("POST /billing/change-plan", guard(hooks.ChangePlan))
	mux.HandleFunc("POST /billing/portal", guard(hooks.Portal))
	mux.HandleFunc("POST /billing/cancel", guard(hooks.Cancel))
	navHref := "/billing"
	if o.Spa != "" {
		navHref = o.Spa
	}
	mux.HandleFunc("GET /billing/nav.json", func(w http.ResponseWriter, r *http.Request) {
		lang := r.URL.Query().Get("lang")
		if lang == "" {
			lang = o.Lang(r)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(w).Encode(map[string]string{"label": BillingNavLabel(lang), "href": navHref}); err != nil {
			logger.Error("uikit billing %s: write nav: %v", o.App, err)
		}
	})
	mux.HandleFunc("GET /referral/fragment", guard(func(w http.ResponseWriter, r *http.Request) {
		lang := r.URL.Query().Get("lang")
		if lang == "" {
			lang = o.Lang(r)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		out := map[string]string{}
		if m := ReferralModal(lang); m != "" {
			out["label"] = ReferralNav(lang)
			out["html"] = string(m)
		}
		if err := json.NewEncoder(w).Encode(out); err != nil {
			logger.Error("uikit billing %s: write referral fragment: %v", o.App, err)
		}
	}))
	return nil
}

func BillingNavLabel(lang string) string {
	if tenantboot.Current() == nil {
		return ""
	}
	return BillingText(lang, "billing.nav")
}
