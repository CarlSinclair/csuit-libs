package uikit

import (
	"bytes"
	"html/template"
	"net/url"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type PickerLimit struct {
	Key   string
	Value int
}

type PickerFeature struct {
	Label string
	Hint  string
	Lane  string
}

type PickerLane struct {
	Key   string
	Label string
}

type PickerAddon struct {
	Key          string
	Label        string
	Hint         string
	MonthlyCents int
	AnnualCents  int
	Selected     bool
	Tagline      string
	Video        string
	Lane         string
}

type PickerUnit struct {
	Field        string
	Label        string
	MonthlyCents int
	AnnualCents  int
	Included     int
	Value        int
}

type PickerPlan struct {
	Key              string
	Name             string
	Desc             string
	Featured         bool
	Current          bool
	MonthlyCents     int
	AnnualCents      int
	ListMonthlyCents int
	Badge            string
	SaveCents        int
	Inherits         string
	Limits           []PickerLimit
	Features         []PickerFeature
	Addons           []PickerAddon
	IncludesAddons   string
	Unit             *PickerUnit
}

type PickerOption struct {
	Value string
	Label string
}

type PickerSelect struct {
	Name    string
	Label   string
	Options []PickerOption
}

type PickerView struct {
	Selects      []PickerSelect
	Lang         string
	Currency     string
	Interval     string
	Currencies   []string
	CurrencyHref func(cur string) string
	Plans        []PickerPlan
	Action       string
	Method       string
	PlanField    string
	CSRF         string
	Hidden       []BillingField
	Money        MoneyFunc
	LimitLabel   func(key string) string
	LimitText    func(key string, n int) string
	SharedAddons []PickerAddon
	ShowFeatures int
	Footnote     string
	Lanes        []PickerLane
	CTA          func(plan PickerPlan) string
	ID           string
}

type pickerCard struct {
	PickerPlan
	Views    []pickerFeatureView
	More     []PickerFeature
	Form     string
	Money    func(int) string
	CTAText  string
	Limits   []string
	SaveText string
	BilledAs string
	From     string
	Inherit  string
	Addons   []pickerAddonRow
}

type pickerFeatureView struct {
	Lane string
	Top  []PickerFeature
	More []PickerFeature
}

type pickerAddonRow struct {
	PickerAddon
	Monthly string
	Annual  string
}

type pickerData struct {
	PickerView
	T             func(string, ...string) string
	Fmt           func(int) string
	Cards         []pickerCard
	Shared        []pickerAddonRow
	Version       string
	Year          bool
	CurrencyLinks []pickerCurrencyLink
}

type pickerCurrencyLink struct {
	Code   string
	Href   string
	Active bool
}

const pickerTemplate = `{{define "picker"}}<link rel="stylesheet" href="/static/ui/ui-planpicker.css?v={{.Version}}">
<div class="pp" id="{{.ID}}"{{if .Lanes}} data-pp-lanes{{end}} data-pp data-currency="{{.Currency}}" data-lang="{{.Lang}}">
<div class="pp-bar">
{{if .CurrencyLinks}}<nav class="pp-currencies" aria-label="{{call .T "picker.currency"}}">{{range .CurrencyLinks}}<a href="{{.Href}}" class="pp-currency{{if .Active}} is-active{{end}}"{{if .Active}} aria-current="true"{{end}}>{{.Code}}</a>{{end}}</nav>{{end}}
<div class="pp-interval" role="radiogroup" aria-label="{{call .T "picker.interval"}}">
<label class="pp-interval-opt"><input type="radio" class="pp-interval-input" name="{{.ID}}-interval" value="month" data-pp-interval{{if not .Year}} checked{{end}}><span>{{call .T "picker.monthly"}}</span></label>
<label class="pp-interval-opt"><input type="radio" class="pp-interval-input" name="{{.ID}}-interval" value="year" data-pp-interval{{if .Year}} checked{{end}}><span>{{call .T "picker.annual"}}</span></label>
</div>
</div>
{{if .Lanes}}<fieldset class="pp-lanes"><legend>{{call .T "picker.lane_question"}}</legend>{{range .Lanes}}<label class="pp-lane"><input type="radio" class="pp-lane-input" name="{{$.ID}}-lane" value="{{.Key}}" data-pp-lane><span>{{.Label}}</span></label>{{end}}</fieldset>{{end}}
<div class="pp-grid">
{{range .Cards}}{{$f := .Form}}<section class="pp-card{{if .Featured}} is-featured{{end}}{{if .Current}} is-current{{end}}" data-pp-card data-includes="{{.IncludesAddons}}" data-monthly="{{.MonthlyCents}}" data-annual="{{.AnnualCents}}"{{if .Unit}} data-unit-monthly="{{.Unit.MonthlyCents}}" data-unit-annual="{{.Unit.AnnualCents}}" data-unit-included="{{.Unit.Included}}"{{end}}>
{{if .Featured}}<span class="pp-flag">{{call $.T "picker.most_popular"}}</span>{{end}}{{if .Current}}<span class="pp-flag pp-flag-current">{{call $.T "picker.current"}}</span>{{end}}
<h3 class="pp-name">{{.Name}}</h3>
{{if .Desc}}<p class="pp-desc">{{.Desc}}</p>{{end}}
<div class="pp-price pp-price-month">{{if .ListMonthlyCents}}<s class="pp-list" data-cents="{{.ListMonthlyCents}}">{{call $.Fmt .ListMonthlyCents}}</s> {{end}}<span class="pp-amount" data-cents="{{.MonthlyCents}}">{{call $.Fmt .MonthlyCents}}</span><span class="pp-per">{{call $.T "picker.per_month"}}</span></div>
{{if .Badge}}<div class="pp-badge">{{.Badge}}</div>{{end}}
<div class="pp-price pp-price-year"><span class="pp-amount" data-cents="{{.AnnualCents}}">{{call $.Fmt .AnnualCents}}</span><span class="pp-per">{{call $.T "picker.per_year"}}</span>
{{if .SaveCents}}<div class="pp-save">{{.SaveText}}</div>{{end}}</div>
<form id="{{.Form}}" method="{{$.Method}}" action="{{$.Action}}" class="pp-form">
{{if $.CSRF}}<input type="hidden" name="csrf_token" value="{{$.CSRF}}">{{end}}{{range $.Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}
<input type="hidden" name="interval" value="{{if $.Year}}year{{else}}month{{end}}" data-pp-interval-field>
<input type="hidden" name="{{$.PlanField}}" value="{{.Key}}">
{{range $.Selects}}<label class="pp-select"><span>{{.Label}}</span><select name="{{.Name}}">{{range .Options}}<option value="{{.Value}}">{{.Label}}</option>{{end}}</select></label>{{end}}
<button type="submit" class="pp-cta{{if .Featured}} pp-cta-primary{{end}}">{{.CTAText}}</button>
</form>
<ul class="pp-features">
{{if .Inherit}}<li class="pp-inherit">{{.Inherit}}</li>{{end}}
{{range .Limits}}<li>{{.}}</li>{{end}}
{{if not .Views}}{{range .Features}}<li{{if .Hint}} title="{{.Hint}}"{{end}}>{{.Label}}</li>{{end}}{{end}}
</ul>
{{if .Views}}{{range .Views}}<div class="pp-laneview" data-lane-view="{{.Lane}}"><ul class="pp-features">{{range .Top}}<li>{{.Label}}</li>{{end}}</ul>
{{if .More}}<details class="pp-more"><summary>{{call $.T "picker.show_all"}}</summary><ul class="pp-features">{{range .More}}<li>{{.Label}}</li>{{end}}</ul></details>{{end}}</div>{{end}}
{{else}}{{if .More}}<details class="pp-more"><summary>{{call $.T "picker.show_all"}}</summary><ul class="pp-features">{{range .More}}<li>{{.Label}}</li>{{end}}</ul></details>{{end}}{{end}}
{{if .Addons}}<fieldset class="pp-addons"><legend>{{call $.T "picker.addons"}}</legend>
{{range .Addons}}<label class="pp-addon"><input type="checkbox" name="addons" value="{{.Key}}" form="{{$f}}" data-pp-addon data-monthly="{{.MonthlyCents}}" data-annual="{{.AnnualCents}}"{{if .Selected}} checked{{end}}><span class="pp-addon-name">{{.Label}}</span><span class="pp-addon-price"><span class="pp-m" data-cents="{{.MonthlyCents}}">{{.Monthly}}</span><span class="pp-y" data-cents="{{.AnnualCents}}">{{.Annual}}</span></span></label>
{{end}}</fieldset>{{end}}
{{if .Unit}}<label class="pp-unit"><span class="pp-unit-name">{{.Unit.Label}}</span><input type="number" class="pp-qty" name="{{.Unit.Field}}" min="{{.Unit.Included}}" max="999" value="{{.Unit.Value}}" form="{{.Form}}" data-pp-qty inputmode="numeric"><span class="pp-unit-price"><span class="pp-m" data-cents="{{.Unit.MonthlyCents}}">+{{call $.Fmt .Unit.MonthlyCents}}</span><span class="pp-y" data-cents="{{.Unit.AnnualCents}}">+{{call $.Fmt .Unit.AnnualCents}}</span></span></label>{{end}}
<div class="pp-total"><span>{{call $.T "picker.total"}}</span><strong data-pp-total data-cents="{{.MonthlyCents}}">{{call $.Fmt .MonthlyCents}}</strong><span class="pp-per pp-per-month">{{call $.T "picker.per_month"}}</span><span class="pp-per pp-per-year">{{call $.T "picker.per_year"}}</span></div>
</section>
{{end}}</div>
{{if .Footnote}}<p class="pp-foot">{{.Footnote}}</p>{{end}}
{{if .Shared}}<section class="pp-card pp-shared" data-pp-shared><h3 class="pp-name">{{call .T "picker.addons_title"}}</h3><p class="pp-desc">{{call .T "picker.addons_sub"}}</p>
<ul class="pp-shared-list">{{range .Shared}}<li class="pp-addon"{{if .Lane}} data-lane="{{.Lane}}"{{end}}><label><input type="checkbox" value="{{.Key}}" data-pp-addon data-key="{{.Key}}" data-monthly="{{.MonthlyCents}}" data-annual="{{.AnnualCents}}"{{if .Selected}} checked{{end}}></label><a href="#{{$.ID}}-ad-{{.Key}}" class="pp-addon-name pp-addon-link" data-pp-open>{{.Label}}</a><span class="pp-addon-price"><span class="pp-m" data-cents="{{.MonthlyCents}}">{{.Monthly}}</span><span class="pp-y" data-cents="{{.AnnualCents}}">{{.Annual}}</span></span></li>{{end}}</ul>
{{range .Shared}}<dialog class="pp-modal" id="{{$.ID}}-ad-{{.Key}}" aria-labelledby="{{$.ID}}-ad-{{.Key}}-h"><h3 id="{{$.ID}}-ad-{{.Key}}-h">{{.Label}}</h3>{{if .Tagline}}<p>{{.Tagline}}</p>{{end}}{{if .Video}}<video controls preload="none" playsinline src="{{.Video}}"></video>{{end}}<form method="dialog"><button class="pp-cta">{{call $.T "picker.close"}}</button></form></dialog>{{end}}
</section>{{end}}
<script src="/static/ui/ui-planpicker.js?v={{.Version}}" defer></script>
</div>{{end}}`

var pickerTmpl = template.Must(template.New("picker").Parse(pickerTemplate))

func RenderPlanPicker(v PickerView) template.HTML {
	if len(v.Plans) == 0 {
		return ""
	}
	if v.Money == nil {
		v.Money = defaultMoney
	}
	if v.Method == "" {
		v.Method = "get"
	}
	if v.PlanField == "" {
		v.PlanField = "plan"
	}
	if v.ID == "" {
		v.ID = "pp"
	}
	t := upsellText(v.Lang)
	d := pickerData{PickerView: v, T: t, Version: Version(), Year: v.Interval == "year"}
	money := func(c int) string { return v.Money(c, v.Currency) }
	d.Fmt = money
	for i, p := range v.Plans {
		card := pickerCard{PickerPlan: p, Form: v.ID + "-" + strconv.Itoa(i)}
		if p.Inherits != "" {
			card.Inherit = t("picker.everything_from", p.Inherits)
		}
		card.CTAText = t("picker.cta", p.Name)
		if v.CTA != nil {
			card.CTAText = v.CTA(p)
		}
		if p.SaveCents > 0 {
			card.SaveText = t("picker.save", money(p.SaveCents))
		}
		for _, l := range p.Limits {
			if l.Value > 0 && v.LimitText != nil {
				if line := v.LimitText(l.Key, l.Value); line != "" {
					card.Limits = append(card.Limits, line)
					continue
				}
			}
			name := limitName(v, t, l.Key)
			if l.Value == 0 {
				card.Limits = append(card.Limits, t("picker.limit_unlimited", name))
			} else {
				card.Limits = append(card.Limits, t("picker.limit_up_to", strconv.Itoa(l.Value), name))
			}
		}
		for _, a := range p.Addons {
			card.Addons = append(card.Addons, pickerAddonRow{PickerAddon: a, Monthly: "+" + money(a.MonthlyCents), Annual: "+" + money(a.AnnualCents)})
		}
		if len(v.Lanes) > 0 {
			for _, ln := range v.Lanes {
				var fl, rest []PickerFeature
				for _, f := range p.Features {
					if f.Lane == ln.Key {
						fl = append(fl, f)
					} else if f.Lane == "" {
						rest = append(rest, f)
					}
				}
				fl = append(fl, rest...)
				view := pickerFeatureView{Lane: ln.Key, Top: fl}
				if v.ShowFeatures > 0 && len(fl) > v.ShowFeatures {
					view.Top, view.More = fl[:v.ShowFeatures], fl[v.ShowFeatures:]
				}
				card.Views = append(card.Views, view)
			}
		} else if v.ShowFeatures > 0 && len(p.Features) > v.ShowFeatures {
			card.More = p.Features[v.ShowFeatures:]
			card.PickerPlan.Features = p.Features[:v.ShowFeatures]
		}
		d.Cards = append(d.Cards, card)
	}
	for _, a := range v.SharedAddons {
		d.Shared = append(d.Shared, pickerAddonRow{PickerAddon: a, Monthly: "+" + money(a.MonthlyCents), Annual: "+" + money(a.AnnualCents)})
	}
	for _, c := range v.Currencies {
		l := pickerCurrencyLink{Code: c, Active: c == v.Currency}
		if v.CurrencyHref != nil {
			l.Href = v.CurrencyHref(c)
		} else {
			l.Href = "?currency=" + url.QueryEscape(c)
		}
		d.CurrencyLinks = append(d.CurrencyLinks, l)
	}
	if len(d.CurrencyLinks) < 2 {
		d.CurrencyLinks = nil
	}
	var b bytes.Buffer
	if err := pickerTmpl.ExecuteTemplate(&b, "picker", d); err != nil {
		logger.Error("uikit planpicker: render failed: %v", err)
		return ""
	}
	return template.HTML(strings.TrimSpace(b.String()))
}

func limitName(v PickerView, t func(string, ...string) string, key string) string {
	if v.LimitLabel != nil {
		if s := v.LimitLabel(key); s != "" && s != key {
			return s
		}
	}
	if s := t("picker.limit." + key); s != "picker.limit."+key {
		return s
	}
	return humanizeKey(key)
}
