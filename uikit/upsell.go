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

func DemoVideo(featureKey string) (video, poster string) {
	if !safeKey(featureKey) {
		return "", ""
	}
	return demoAsset(featureKey + ".webm"), demoAsset(featureKey + ".jpg")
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
	Lang   string
	Offer  *tenantself.UpsellOffer
	Money  MoneyFunc
	Label  func(key string) string
	Hint   string
	CSRF   string
	Back   string
	Action string
}

type upsellData struct {
	UpsellView
	T            func(string, ...string) string
	Video        string
	Poster       string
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
	Version      string
}

const upsellTemplate = `{{define "upsell"}}<link rel="stylesheet" href="/static/ui/ui-upsell.css?v={{.Version}}">
<div class="upsell-backdrop"><section class="upsell" role="dialog" aria-modal="true" aria-labelledby="upsell-title">
<a href="{{.Back}}" class="close-x" aria-label="{{call .T "upsell.close"}}">&times;</a>
{{if .Video}}<video class="upsell-demo" src="{{.Video}}"{{if .Poster}} poster="{{.Poster}}"{{end}} autoplay loop muted playsinline preload="metadata" aria-hidden="true"></video>{{end}}
<h2 id="upsell-title" class="upsell-title">{{.Title}}</h2>
<p class="upsell-line">{{.Line}}</p>
<div class="upsell-options">
{{if and (not .Limit) .Offer.Addon.Available}}<form method="POST" action="{{.Action}}" class="upsell-option">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .AddonFields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}
<span class="upsell-option-name">{{call .T "upsell.option_addon" .Feature}}</span>
<span class="upsell-price">{{.AddonPrice}}</span>
<button type="submit" class="upsell-btn">{{call .T "upsell.addon_cta" .Feature}}</button>
</form>{{end}}
{{if .Offer.Upgrade.Available}}<form method="POST" action="{{.Action}}" class="upsell-option upsell-option-plan">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .UpgradeField}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}
<span class="upsell-option-name">{{call .T "upsell.option_plan" .PlanName}}</span>
<span class="upsell-price">{{.PlanPrice}}</span>
{{if .Save}}<span class="upsell-save">{{.Save}}</span>{{end}}
<button type="submit" class="upsell-btn upsell-btn-primary">{{call .T "upsell.plan_cta" .PlanName}}</button>
</form>{{end}}
</div>
<p class="upsell-foot"><a href="{{.Back}}">{{call .T "upsell.dismiss"}}</a></p>
</section></div>{{end}}
{{define "upsell_none"}}<link rel="stylesheet" href="/static/ui/ui-upsell.css?v={{.Version}}">
<div class="upsell-backdrop"><section class="upsell" role="dialog" aria-modal="true" aria-labelledby="upsell-title">
<a href="{{.Back}}" class="close-x" aria-label="{{call .T "upsell.close"}}">&times;</a>
<h2 id="upsell-title" class="upsell-title">{{.Title}}</h2>
<p class="upsell-line">{{.Line}}</p>
<p class="upsell-foot"><a href="/billing">{{call .T "upsell.billing_link"}}</a> &middot; <a href="{{.Back}}">{{call .T "upsell.dismiss"}}</a></p>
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
		if o.Current > 0 {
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
		d.Video, d.Poster = DemoVideo(o.Key)
	}
	if o.Addon.Available {
		d.AddonPrice = per(o.Addon.Cents)
		d.AddonFields = []BillingField{{"plan", o.Plan}, {"interval", o.Interval}, {"addons", o.Addon.AddonsCSV}}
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

func UpgradeFeatureURL(featureKey, back string) string {
	q := url.Values{"feature": {featureKey}}
	if back != "" {
		q.Set("back", back)
	}
	return "/upgrade?" + q.Encode()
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
