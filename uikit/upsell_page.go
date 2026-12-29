package uikit

import (
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/currency"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantself"
)

var errUpsellOptions = errors.New("uikit upsell: App and Allow are required")

func defaultMoney(cents int, cur string) string { return currency.Format(int64(cents), cur) }

type UpsellMountOptions struct {
	App   string
	Brand string
	Home  string
	Allow func(w http.ResponseWriter, r *http.Request) bool
	Lang  func(r *http.Request) string
	Money MoneyFunc
	Label func(r *http.Request, key string) string
	// Info explains a module: a line of text and, when they are not named after
	// its key, its demos.
	Info   func(r *http.Request, featureKey string) (line string, media []Demo)
	CSRF   func(r *http.Request) string
	Render func(w http.ResponseWriter, r *http.Request, v BillingView)
	Action string
}

const upsellStandalone = `<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}} - {{.Brand}}</title><link rel="stylesheet" href="/static/ui/ui-tokens.css?v={{.Version}}"><link rel="stylesheet" href="/static/ui/ui-components.css?v={{.Version}}"></head>
<body class="billing-standalone">{{.Body}}</body></html>`

var upsellStandaloneTmpl = template.Must(template.New("upsell_standalone").Parse(upsellStandalone))

func safeBack(v string) string {
	if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") && !strings.ContainsAny(v, "\\\r\n") && len(v) <= 512 {
		return v
	}
	return ""
}

// explain is what is known about a module, with the modules a bundle holds.
func (o UpsellMountOptions) explain(r *http.Request, lang, key string) PickerInfo {
	one := func(k string) PickerInfo {
		out := PickerInfo{Key: k, Label: o.moduleLabel(r, k)}
		out.Tagline, out.Media = o.Info(r, k)
		if out.Media == nil {
			out.Media = Demos(o.App, k, lang)
		}
		return out
	}
	out := one(key)
	st, err := tenantself.GetOwnSubscriptionStatus()
	if err != nil || st == nil {
		logger.Error("uikit upsell %s: the modules of %q could not be read: %v", o.App, key, err)
		return out
	}
	for _, m := range st.Modules {
		if m.Key != key {
			continue
		}
		if out.Label == "" {
			out.Label = m.Label
		}
		for _, k := range m.Includes {
			if p := one(k); p.Label != "" {
				out.Parts = append(out.Parts, p)
			}
		}
	}
	return out
}

func (o UpsellMountOptions) moduleLabel(r *http.Request, key string) string {
	if o.Label == nil {
		return ""
	}
	for _, k := range []string{"module_" + key, "feat_" + key + "_title", key} {
		if s := o.Label(r, k); s != "" && s != k {
			return s
		}
	}
	return ""
}

func MountUpsell(mux *http.ServeMux, o UpsellMountOptions) error {
	if o.App == "" || o.Allow == nil {
		return errUpsellOptions
	}
	if o.Lang == nil {
		o.Lang = billingLang
	}
	if o.Money == nil {
		o.Money = defaultMoney
	}
	mux.HandleFunc("GET /upgrade", func(w http.ResponseWriter, r *http.Request) {
		if !o.Allow(w, r) {
			return
		}
		lang := o.Lang(r)
		q := r.URL.Query()
		back := safeBack(q.Get("back"))
		if back == "" {
			back = o.Home
		}
		if back == "" {
			back = "/"
		}
		kind, key := "feature", q.Get("feature")
		if key == "" {
			kind, key = "limit", q.Get("limit")
		}
		page := func(status int, body template.HTML) {
			title := BillingText(lang, "upsell.page_title")
			if o.Render != nil {
				o.Render(w, r, BillingView{Lang: lang, Title: title, Brand: o.Brand, Home: o.Home, Back: back, Body: body, Status: status})
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'none'; img-src 'self' data:; media-src 'self'; font-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
			w.WriteHeader(status)
			if err := upsellStandaloneTmpl.Execute(w, map[string]any{"Lang": lang, "Title": title, "Brand": o.Brand, "Body": body, "Version": Version()}); err != nil {
				logger.Error("uikit upsell %s: render failed: %v", o.App, err)
			}
		}
		if !safeKey(key) {
			logger.Warn("uikit upsell %s: refused kind=%q key=%q", o.App, kind, key)
			page(http.StatusBadRequest, RenderUpsellNone(lang, back, "upsell.none_title", "upsell.none_line"))
			return
		}
		current, _ := strconv.Atoi(q.Get("current"))
		offer, err := tenantself.GetUpsellOffer(kind, key, current)
		if err != nil || offer == nil {
			if kind == "feature" && o.Info != nil {
				in := o.explain(r, lang, key)
				if in.Tagline != "" && in.Label != "" {
					page(http.StatusOK, RenderUpsellInfo(UpsellView{App: o.App, Lang: lang, Back: back, FeatureKey: key, Media: in.Media, Parts: in.Parts}, in.Label, in.Tagline))
					return
				}
			}
			logger.Warn("uikit upsell %s: no offer kind=%q key=%q current=%d err=%v", o.App, kind, key, current, err)
			page(http.StatusOK, RenderUpsellNone(lang, back, "upsell.none_title", "upsell.none_line"))
			return
		}
		v := UpsellView{App: o.App, Lang: lang, Offer: offer, Money: o.Money, Back: back, Action: o.Action}
		if o.Label != nil {
			v.Label = func(k string) string { return o.Label(r, k) }
		}
		if o.Info != nil && kind == "feature" {
			in := o.explain(r, lang, key)
			v.Hint, v.Media, v.Parts = in.Tagline, in.Media, in.Parts
		}
		if o.CSRF != nil {
			v.CSRF = o.CSRF(r)
		}
		page(http.StatusOK, RenderUpsell(v))
	})
	return nil
}
