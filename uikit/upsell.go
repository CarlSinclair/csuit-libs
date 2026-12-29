package uikit

import (
	"bytes"
	"embed"
	"html/template"
	"net/url"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantself"
)

//go:embed all:demos
var demoFS embed.FS

func demoAsset(name string) string {
	if _, err := demoFS.Open("demos/" + name); err != nil {
		return ""
	}
	return Prefix + "demos/" + name
}

// Demo is one piece of module media: a video with its poster, or a screenshot,
// which has only the poster.
type Demo struct{ Video, Poster string }

const maxDemos = 6

// Demos returns a module's media in order: the files named
// <app>.<module>, <app>.<module>-2 and so on, then the ones without an app
// name, which are for modules that look the same in every app (international,
// smart discounts, custom domain). Media of a module that differs between apps
// must carry the app name.
func Demos(app, featureKey, lang string) []Demo {
	if !safeKey(app) || !safeKey(featureKey) {
		return nil
	}
	var out []Demo
	for _, prefix := range []string{app + ".", ""} {
		for i := 1; i <= maxDemos; i++ {
			name := prefix + featureKey
			if i > 1 {
				name += "-" + strconv.Itoa(i)
			}
			d := demoFiles(name, lang)
			if d == (Demo{}) {
				break
			}
			out = append(out, d)
		}
	}
	return out
}

func demoFiles(name, lang string) Demo {
	var names []string
	if safeKey(lang) {
		names = append(names, name+"."+lang)
	}
	names = append(names, name, name+".en")
	for _, n := range names {
		if v := demoAsset(n + ".webm"); v != "" {
			return Demo{Video: v, Poster: demoAsset(n + ".jpg")}
		}
	}
	for _, n := range names {
		if p := demoAsset(n + ".jpg"); p != "" {
			return Demo{Poster: p}
		}
	}
	return Demo{}
}

func safeKey(k string) bool {
	if k == "" || len(k) > 64 {
		return false
	}
	for _, c := range k {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

type UpsellView struct {
	App    string
	Lang   string
	Offer  *tenantself.UpsellOffer
	Money  MoneyFunc
	Label  func(key string) string
	Hint   string
	CSRF   string
	Back   string
	Action string

	FeatureKey string
	// Media is what the module looks like; the demos named after its key when nil.
	Media []Demo
	// Parts are the modules a bundle holds.
	Parts []PickerInfo
}

type upsellData struct {
	UpsellView
	T            func(string, ...string) string
	Limit        bool
	Title        string
	Line         string
	Feature      string
	PlanName     string
	AddonPrice   string
	PlanPrice    string
	Save         string
	AddonFields  []BillingField
	UpgradeField []BillingField
	UnitPrice    string
	UnitFields   []BillingField
	Version      string
}

const upsellTemplate = `{{define "upsell_media"}}{{range .}}{{if .Video}}<video class="upsell-demo" src="{{.Video}}"{{if .Poster}} poster="{{.Poster}}"{{end}} autoplay loop muted playsinline preload="metadata" aria-hidden="true"></video>{{else if .Poster}}<img class="upsell-demo" src="{{.Poster}}" alt="">{{end}}{{end}}{{end}}
{{define "upsell_parts"}}{{range .Parts}}<details class="upsell-part"{{if .Media}} open{{end}}><summary>{{.Label}}</summary>{{if .Tagline}}<p class="upsell-line">{{.Tagline}}</p>{{end}}{{template "upsell_media" .Media}}</details>{{end}}{{end}}
{{define "upsell"}}<link rel="stylesheet" href="/static/ui/ui-upsell.css?v={{.Version}}">
<div class="upsell-backdrop"><section class="upsell" data-over role="dialog" aria-modal="true" aria-labelledby="upsell-title">
<a href="{{.Back}}" class="close-x" aria-label="{{call .T "upsell.close"}}">&times;</a>
{{template "upsell_media" .Media}}
<h2 id="upsell-title" class="upsell-title">{{.Title}}</h2>
<p class="upsell-line">{{.Line}}</p>
{{template "upsell_parts" .}}
{{if .Limit}}<p class="upsell-line">{{call .T "upsell.limit_free"}}</p>{{end}}
<div class="upsell-options">
{{if and (not .Limit) .Offer.Addon.Available}}<form method="POST" action="{{.Action}}" class="upsell-option">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .AddonFields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}
<span class="upsell-option-name">{{call .T "upsell.option_addon" .Feature}}</span>
<span class="upsell-price">{{.AddonPrice}}</span>
<button type="submit" class="upsell-btn">{{call .T "upsell.addon_cta" .Feature}}</button>
</form>{{end}}
{{if and .Limit .Offer.Unit.Available}}<form method="POST" action="{{.Action}}" class="upsell-option">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .UnitFields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}
<span class="upsell-option-name">{{call .T "upsell.location_option"}}</span>
<span class="upsell-price">{{.UnitPrice}}</span>
<button type="submit" class="upsell-btn">{{call .T "upsell.location_cta"}}</button>
</form>{{end}}
{{if .Offer.Upgrade.Available}}<form method="POST" action="{{.Action}}" class="upsell-option upsell-option-plan">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .UpgradeField}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}
<span class="upsell-option-name">{{call .T "upsell.option_plan" .PlanName}}</span>
<span class="upsell-price">{{.PlanPrice}}</span>
{{if .Save}}<span class="upsell-save">{{.Save}}</span>{{end}}
<button type="submit" class="upsell-btn upsell-btn-primary">{{call .T "upsell.plan_cta" .PlanName}}</button>
</form>{{end}}
</div>
<p class="upsell-foot" data-over-close><a href="{{.Back}}">{{call .T "upsell.dismiss"}}</a></p>
</section></div>{{end}}
{{define "upsell_none"}}<link rel="stylesheet" href="/static/ui/ui-upsell.css?v={{.Version}}">
<div class="upsell-backdrop"><section class="upsell" data-over role="dialog" aria-modal="true" aria-labelledby="upsell-title">
<a href="{{.Back}}" class="close-x" aria-label="{{call .T "upsell.close"}}">&times;</a>
{{template "upsell_media" .Media}}
<h2 id="upsell-title" class="upsell-title">{{.Title}}</h2>
<p class="upsell-line">{{.Line}}</p>
{{template "upsell_parts" .}}
<p class="upsell-foot" data-over-close><a href="{{.Back}}">{{call .T "upsell.dismiss"}}</a></p>
</section></div>{{end}}`

var upsellTmpl = template.Must(template.New("upsell").Parse(upsellTemplate))

func upsellText(lang string) func(string, ...string) string {
	return func(key string, args ...string) string {
		s := BillingText(lang, key)
		if len(args) == 0 {
			return s
		}
		pairs := make([]string, 0, len(args)*2)
		for i, a := range args {
			pairs = append(pairs, "{"+strconv.Itoa(i)+"}", a)
		}
		return strings.NewReplacer(pairs...).Replace(s)
	}
}

func humanizeKey(k string) string {
	if i := strings.LastIndex(k, "."); i >= 0 {
		k = k[i+1:]
	}
	k = strings.TrimPrefix(k, "max_")
	return strings.ReplaceAll(k, "_", " ")
}

func titleCase(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func RenderUpsell(v UpsellView) template.HTML {
	d := upsellData{UpsellView: v, T: upsellText(v.Lang), Version: Version()}
	if v.Action == "" {
		d.Action = "/billing/change-preview"
	}
	if v.Back == "" {
		d.Back = "/"
	}
	label := func(k string) string {
		if k == "" {
			return ""
		}
		if v.Label != nil {
			if s := v.Label(k); s != "" && s != k {
				return s
			}
		}
		return titleCase(humanizeKey(k))
	}
	o := v.Offer
	d.Limit = o.Kind == "limit"
	d.Feature = label(o.LabelKey)
	if d.Feature == "" {
		d.Feature = label(o.Key)
	}
	d.PlanName = label(o.Upgrade.LabelKey)
	if d.PlanName == "" {
		d.PlanName = o.Upgrade.Key
	}
	per := func(cents int) string {
		money := v.Money(cents, o.Currency)
		if o.Interval == "year" {
			return d.T("upsell.per_year", money)
		}
		return d.T("upsell.per_month", money)
	}
	if d.Limit {
		d.Title = d.T("upsell.limit_title")
		limitName := humanizeKey(o.Key)
		if v.Label != nil {
			if s := v.Label("limit." + o.Key); s != "" && s != "limit."+o.Key {
				limitName = s
			}
		}
		target := d.T("upsell.unlimited")
		if !o.Upgrade.Unlimited {
			target = strconv.Itoa(o.Upgrade.Limit)
		}
		if !o.Upgrade.Available && o.Unit.Available {
			d.Line = d.T("upsell.location_line", strconv.Itoa(o.Unit.Units-1))
		} else if o.Current > 0 {
			d.Line = d.T("upsell.limit_line", strconv.Itoa(o.Current), limitName, d.PlanName, target)
		} else {
			d.Line = d.T("upsell.limit_line_nocur", limitName, d.PlanName, target)
		}
	} else {
		d.Title = d.T("upsell.locked_title", d.Feature)
		d.Line = v.Hint
		if d.Line == "" {
			d.Line = d.T("upsell.locked_line", d.Feature)
		}
		if d.Media == nil {
			d.Media = Demos(v.App, o.Key, v.Lang)
		}
	}
	if o.Addon.Available {
		d.AddonPrice = per(o.Addon.Cents)
		d.AddonFields = []BillingField{{"plan", o.Plan}, {"interval", o.Interval}, {"addons", o.Addon.AddonsCSV}}
	}
	if d.Limit && o.Unit.Available {
		d.UnitPrice = per(o.Unit.Cents)
		d.UnitFields = []BillingField{{"plan", o.Plan}, {"interval", o.Interval}, {"addons", o.Unit.AddonsCSV}, {"locations", strconv.Itoa(o.Unit.Units)}}
	}
	if o.Upgrade.Available {
		d.PlanPrice = per(o.Upgrade.Cents)
		if !d.Limit {
			d.PlanPrice += " - " + d.T("upsell.includes", d.Feature)
		}
		if o.Upgrade.SavingsCents > 0 {
			d.Save = d.T("upsell.save_year", v.Money(o.Upgrade.SavingsCents, o.Currency))
		}
		d.UpgradeField = []BillingField{{"plan", o.Upgrade.Key}, {"interval", o.Interval}, {"addons", o.Upgrade.AddonsCSV}}
	}
	var b bytes.Buffer
	if err := upsellTmpl.ExecuteTemplate(&b, "upsell", d); err != nil {
		logger.Error("uikit: upsell render failed kind=%q key=%q: %v", o.Kind, o.Key, err)
		return template.HTML("<!-- uikit: upsell failed -->")
	}
	return template.HTML(b.String())
}

func RenderUpsellNone(lang, back, titleKey, lineKey string) template.HTML {
	d := upsellData{UpsellView: UpsellView{Lang: lang, Back: back}, T: upsellText(lang), Version: Version()}
	if d.Back == "" {
		d.Back = "/"
	}
	d.Title, d.Line = d.T(titleKey), d.T(lineKey)
	var b bytes.Buffer
	if err := upsellTmpl.ExecuteTemplate(&b, "upsell_none", d); err != nil {
		logger.Error("uikit: upsell notice render failed: %v", err)
		return template.HTML("<!-- uikit: upsell failed -->")
	}
	return template.HTML(b.String())
}

func RenderUpsellInfo(v UpsellView, title, line string) template.HTML {
	d := upsellData{UpsellView: v, T: upsellText(v.Lang), Version: Version(), Title: title, Line: line}
	if d.Back == "" {
		d.Back = "/"
	}
	if d.Media == nil {
		d.Media = Demos(v.App, v.FeatureKey, v.Lang)
	}
	var b bytes.Buffer
	if err := upsellTmpl.ExecuteTemplate(&b, "upsell_none", d); err != nil {
		logger.Error("uikit: upsell info render failed key=%q: %v", v.FeatureKey, err)
		return template.HTML("<!-- uikit: upsell failed -->")
	}
	return template.HTML(b.String())
}

func UpgradeFeatureURL(featureKey, back string) string {
	q := url.Values{"feature": {featureKey}}
	if back != "" {
		q.Set("back", back)
	}
	return "/upgrade?" + q.Encode()
}

// LimitHref is the target of an add button: open while there is room under the
// plan cap, the upgrade interstitial once the cap is reached.
func LimitHref(open, limitKey string, limit, used int, back string) string {
	if limit > 0 && used >= limit {
		return UpgradeLimitURL(limitKey, used, back)
	}
	return open
}

func UpgradeLimitURL(limitKey string, current int, back string) string {
	q := url.Values{"limit": {limitKey}}
	if current > 0 {
		q.Set("current", strconv.Itoa(current))
	}
	if back != "" {
		q.Set("back", back)
	}
	return "/upgrade?" + q.Encode()
}
