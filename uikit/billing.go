package uikit

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantself"
)

//go:embed billing_locales/*.json
var billingLocaleFS embed.FS

var (
	billingOnce sync.Once
	billingStr  map[string]map[string]string
)

func loadBillingStrings() {
	billingStr = map[string]map[string]string{}
	entries, err := billingLocaleFS.ReadDir("billing_locales")
	if err != nil {
		logger.Error("uikit: billing locales unreadable: %v", err)
		return
	}
	for _, e := range entries {
		raw, err := billingLocaleFS.ReadFile("billing_locales/" + e.Name())
		if err != nil {
			logger.Error("uikit: billing locale %s unreadable: %v", e.Name(), err)
			continue
		}
		m := map[string]string{}
		if err := json.Unmarshal(raw, &m); err != nil {
			logger.Error("uikit: billing locale %s invalid: %v", e.Name(), err)
			continue
		}
		billingStr[strings.TrimSuffix(e.Name(), ".json")] = m
	}
}

func BillingText(lang, key string) string {
	billingOnce.Do(loadBillingStrings)
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	if v := billingStr[strings.ToLower(lang)][key]; v != "" {
		return v
	}
	if v := billingStr["en"][key]; v != "" {
		return v
	}
	return key
}

type BillingField struct{ Name, Value string }

type BillingInvoice struct {
	Date, Method, Amount, Status, PayURL, ReceiptURL string
}

type BillingPending struct {
	Name, Amount, EffectiveAt string
	Withdraw                  []BillingField
}

type BillingPreview struct {
	Name        string
	Lines       []string
	Amount      string
	Yearly      bool
	DueNow      string
	Immediate   bool
	Unchanged   bool
	HasMethod   bool
	EffectiveAt string
	Fields      []BillingField
}

type BillingPage struct {
	Lang         string
	CSRF         string
	Base         string
	LoadError    bool
	Status       *tenantself.SubscriptionStatus
	PlanName     string
	Amount       string
	Pending      *BillingPending
	Preview      *BillingPreview
	Invoices     []BillingInvoice
	InvoiceError bool
	ChangeAction string
	Hidden       []BillingField
	NoCancel     bool
}

type billingView struct {
	BillingPage
	T func(string) string
}

func (b billingView) Subscribed() bool { return b.Status != nil && b.Status.Plan != "" }

func (b billingView) CanCancel() bool {
	return !b.NoCancel && b.Status != nil && b.Status.Status == "active"
}

func (b billingView) AutoRenew() bool { return b.Status != nil && b.Status.RecurringMode == "auto" }

func (b billingView) Interval() string {
	if b.Status == nil {
		return ""
	}
	if b.Status.Interval != "" {
		return b.Status.Interval
	}
	if b.Status.Plan == "annual" {
		return "year"
	}
	return "month"
}

const billingTemplate = `
{{define "billing_head"}}{{if .LoadError}}<div class="card"><p class="opacity-80">{{call .T "billing.load_error"}}</p></div>
{{else if not .Subscribed}}<div class="card"><p class="opacity-80">{{call .T "billing.none"}}</p></div>
{{else}}
<div class="card">
<div class="billing-summary-grid">
<div class="form-group"><label>{{call .T "billing.plan"}}</label><div>{{if .PlanName}}{{.PlanName}} - {{end}}{{if eq .Status.Plan "annual"}}{{call .T "billing.annual"}}{{else if eq .Status.Plan "monthly"}}{{call .T "billing.monthly"}}{{else}}{{.Status.Plan}}{{end}}</div></div>
<div class="form-group"><label>{{call .T "billing.status"}}</label><div>{{if eq .Status.Status "active"}}<span class="badge badge-success">{{call .T "billing.status_active"}}</span>{{else if eq .Status.Status "past_due"}}<span class="badge badge-danger">{{call .T "billing.status_past_due"}}</span>{{else if eq .Status.Status "suspended"}}<span class="badge badge-danger">{{call .T "billing.status_suspended"}}</span>{{else if eq .Status.Status "comp"}}<span class="badge badge-secondary">{{call .T "billing.status_comp"}}</span>{{else if eq .Status.Status "canceled"}}<span class="badge badge-secondary">{{call .T "billing.status_canceled"}}</span>{{else}}<span class="badge badge-secondary">{{.Status.Status}}</span>{{end}}</div></div>
<div class="form-group"><label>{{call .T "billing.amount"}}</label><div>{{.Amount}}</div></div>
{{if .Status.CurrentPeriodEnd}}<div class="form-group"><label>{{call .T "billing.renews"}}</label><div><time data-local-time="short" datetime="{{.Status.CurrentPeriodEnd}}">{{.Status.CurrentPeriodEnd}}</time></div></div>{{end}}
{{if .Status.StartedAt}}<div class="form-group"><label>{{call .T "billing.started"}}</label><div><time data-local-time="short" datetime="{{.Status.StartedAt}}">{{.Status.StartedAt}}</time></div></div>{{end}}
</div>
{{if eq .Status.Status "past_due"}}<p class="alert alert-error mt-20">{{call .T "billing.past_due_note"}}</p>{{end}}
<div class="billing-actions mt-20">
<form method="POST" action="{{.Base}}/portal"><input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit" class="btn">{{if .Status.HasPortal}}{{call .T "billing.manage"}}{{else}}{{call .T "billing.pay_now"}}{{end}}</button></form>
{{if .CanCancel}}{{if .Status.CanceledAt}}<p class="opacity-70 mb-0">{{call .T "billing.cancel_pending"}} <time data-local-time="short" datetime="{{.Status.CanceledAt}}">{{.Status.CanceledAt}}</time></p>
<form method="POST" action="{{.Base}}/cancel"><input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="hidden" name="undo" value="1"><button type="submit" class="btn btn-secondary">{{call .T "billing.undo_cancel"}}</button></form>
{{else}}<form method="POST" action="{{.Base}}/cancel" data-confirm="{{call .T "billing.cancel_confirm"}}"><input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit" class="btn btn-danger">{{call .T "billing.cancel"}}</button></form>{{end}}{{end}}
</div>
<p class="opacity-70 mt-10 billing-note">{{if .AutoRenew}}{{call .T "billing.auto_renew_note"}}{{else}}{{call .T "billing.manual_renew_note"}}{{end}}</p>
</div>
{{with .Pending}}<div class="card mt-20"><h2 class="mt-0">{{call $.T "billing.scheduled_title"}}</h2>
<p>{{call $.T "billing.scheduled_body"}}: <strong>{{.Name}}</strong>, {{.Amount}}, <time data-local-time="short" datetime="{{.EffectiveAt}}">{{.EffectiveAt}}</time></p>
<form method="POST" action="{{$.ChangeAction}}"><input type="hidden" name="csrf_token" value="{{$.CSRF}}">{{range $.Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}{{range .Withdraw}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit" class="btn btn-secondary btn-sm">{{call $.T "billing.scheduled_cancel"}}</button></form></div>{{end}}
{{with .Preview}}<div class="card mt-20 billing-preview"><h2 class="mt-0">{{call $.T "billing.preview_title"}}</h2>
<p><strong>{{.Name}}</strong>{{range .Lines}} + {{.}}{{end}}</p>
<p>{{.Amount}} / {{if .Yearly}}{{call $.T "billing.per_year"}}{{else}}{{call $.T "billing.per_month"}}{{end}}</p>
{{if .Unchanged}}<p>{{call $.T "billing.preview_withdraw"}}</p>
{{else if .Immediate}}<p>{{call $.T "billing.preview_due_now"}}: <strong>{{.DueNow}}</strong></p><p class="opacity-70 billing-note">{{if .HasMethod}}{{call $.T "billing.preview_charge_method"}}{{else}}{{call $.T "billing.preview_charge_page"}}{{end}}</p>
{{else}}<p>{{call $.T "billing.preview_starts"}}: <time data-local-time="short" datetime="{{.EffectiveAt}}">{{.EffectiveAt}}</time></p><p class="opacity-70 billing-note">{{call $.T "billing.preview_no_credit"}}</p>{{end}}
<form method="POST" action="{{$.ChangeAction}}" class="billing-actions mt-20"><input type="hidden" name="csrf_token" value="{{$.CSRF}}">{{range $.Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}{{range .Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit" class="btn">{{call $.T "billing.preview_confirm"}}</button><a href="{{$.Base}}" class="btn btn-secondary">{{call $.T "billing.preview_back"}}</a></form></div>{{end}}
{{end}}
{{end}}

{{define "billing_invoices"}}{{if not .LoadError}}<div class="card mt-20"><h2 class="mt-0">{{call .T "billing.invoices_title"}}</h2>
{{if .InvoiceError}}<p class="opacity-80">{{call .T "billing.invoices_load_error"}}</p>
{{else if not .Invoices}}<p class="opacity-80">{{call .T "billing.invoices_empty"}}</p>
{{else}}<div class="table-scroll"><table class="w-100"><thead><tr><th>{{call .T "billing.inv_date"}}</th><th>{{call .T "billing.inv_method"}}</th><th>{{call .T "billing.amount"}}</th><th>{{call .T "billing.status"}}</th><th></th></tr></thead><tbody>
{{range .Invoices}}<tr><td><time data-local-time="short" datetime="{{.Date}}">{{.Date}}</time></td><td>{{.Method}}</td><td>{{.Amount}}</td><td>{{.Status}}</td><td>{{if .PayURL}}<a href="{{.PayURL}}" class="btn btn-sm" target="_blank" rel="noopener">{{call $.T "billing.inv_pay"}}</a>{{end}}{{if .ReceiptURL}}<a href="{{.ReceiptURL}}" class="btn btn-sm" target="_blank" rel="noopener noreferrer">{{call $.T "billing.inv_receipt"}}</a>{{end}}</td></tr>{{end}}
</tbody></table></div>{{end}}</div>{{end}}{{end}}
`

var billingTmpl = template.Must(template.New("billing").Parse(billingTemplate))

func RenderBilling(p BillingPage) template.HTML { return renderBilling(p, "billing_head") }

func RenderBillingInvoices(p BillingPage) template.HTML { return renderBilling(p, "billing_invoices") }

func renderBilling(p BillingPage, name string) template.HTML {
	if p.Base == "" {
		p.Base = "/billing"
	}
	if p.ChangeAction == "" {
		p.ChangeAction = p.Base + "/change-plan"
	}
	lang := p.Lang
	v := billingView{BillingPage: p, T: func(k string) string { return BillingText(lang, k) }}
	var b bytes.Buffer
	if err := billingTmpl.ExecuteTemplate(&b, name, v); err != nil {
		logger.Error("uikit: billing page render failed: %v", err)
		return template.HTML("<!-- uikit: billing failed -->")
	}
	return template.HTML(b.String())
}

type MoneyFunc func(cents int, currency string) string

func LoadBilling(p *BillingPage, money MoneyFunc) {
	st, err := tenantself.GetOwnSubscriptionStatus()
	if errors.Is(err, tenantself.ErrNotTenant) {
		p.LoadError = true
		return
	}
	if err != nil {
		logger.Error("uikit: billing subscription status lookup failed: %v", err)
		p.LoadError = true
		return
	}
	p.Status = st
	p.Amount = money(st.AmountCents, st.Currency)
	if st.Pending != nil {
		p.Pending = &BillingPending{Amount: money(st.Pending.AmountCents, st.Currency), EffectiveAt: st.Pending.EffectiveAt, Name: st.Pending.CatalogPlan, Withdraw: []BillingField{{"plan", st.CatalogPlan}, {"interval", st.Interval}, {"addons", st.Addons}}}
		if st.Locations > 0 {
			p.Pending.Withdraw = append(p.Pending.Withdraw, BillingField{"locations", strconv.Itoa(st.Locations)})
		}
	}
	invs, err := tenantself.GetOwnInvoices()
	if err != nil {
		logger.Error("uikit: billing invoice history lookup failed: %v", err)
		p.InvoiceError = true
		return
	}
	for _, inv := range invs {
		p.Invoices = append(p.Invoices, BillingInvoice{Date: inv.Date, Method: inv.Method, Amount: money(inv.AmountCents, inv.Currency), Status: inv.Status, PayURL: inv.PayURL})
	}
}

type BillingHooks struct {
	Money MoneyFunc
	Base  string
	Lang  func(r *http.Request) string
	Flash func(w http.ResponseWriter, r *http.Request, kind, text string)
	Audit func(r *http.Request, action string, meta map[string]any)
	Names func(plan string, addons []string) (planName string, addonNames []string)
	Show  func(w http.ResponseWriter, r *http.Request, p *BillingPreview)
	After func()
}

type changeForm struct {
	Plan, Interval string
	Addons         []string
	Locations      int
}

func parseChangeForm(r *http.Request) (changeForm, error) {
	if err := r.ParseForm(); err != nil {
		return changeForm{}, err
	}
	f := changeForm{Plan: strings.TrimSpace(r.FormValue("plan")), Interval: strings.TrimSpace(r.FormValue("interval"))}
	for _, raw := range r.Form["addons"] {
		for _, a := range strings.Split(raw, ",") {
			if a = strings.TrimSpace(a); a != "" {
				f.Addons = append(f.Addons, a)
			}
		}
	}
	if lv := strings.TrimSpace(r.FormValue("locations")); lv != "" {
		n, err := strconv.Atoi(lv)
		if err != nil || n < 1 {
			return changeForm{}, fmt.Errorf("invalid locations %q", lv)
		}
		f.Locations = n
	}
	return f, nil
}

func (h BillingHooks) ChangePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, h.base(), http.StatusSeeOther)
		return
	}
	f, err := parseChangeForm(r)
	if err != nil {
		logger.Error("billing change preview: bad form host=%q err=%v", r.Host, err)
		h.fail(w, r, "billing.change_failed")
		return
	}
	q, err := tenantself.QuoteOwnPlanChange(f.Plan, f.Interval, strings.Join(f.Addons, ","), f.Locations)
	if err != nil {
		code := ""
		if q != nil {
			code = q.Code
		}
		logger.Warn("billing change preview: quote failed host=%q plan=%q interval=%q code=%q err=%v", r.Host, f.Plan, f.Interval, code, err)
		h.ChangeError(w, r, code)
		return
	}
	if q.Unchanged {
		st, serr := tenantself.GetOwnSubscriptionStatus()
		if serr != nil {
			logger.Error("billing change preview: status lookup failed host=%q err=%v", r.Host, serr)
			h.fail(w, r, "billing.change_failed")
			return
		}
		if st.Pending == nil {
			h.fail(w, r, "billing.change_unchanged")
			return
		}
	}
	p := PreviewFromQuote(q, h.Money)
	p.Name = q.CatalogPlan
	addons := f.Addons
	if q.Addons != "" {
		addons = strings.Split(q.Addons, ",")
	}
	if h.Names != nil {
		p.Name, p.Lines = h.Names(q.CatalogPlan, addons)
	}
	p.Fields = []BillingField{{"plan", q.CatalogPlan}, {"interval", q.Interval}, {"addons", strings.Join(addons, ",")}}
	if f.Locations > 0 {
		p.Fields = append(p.Fields, BillingField{"locations", strconv.Itoa(f.Locations)})
	}
	h.Show(w, r, p)
}

func (h BillingHooks) ChangePlan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, h.base(), http.StatusSeeOther)
		return
	}
	f, err := parseChangeForm(r)
	if err != nil {
		logger.Error("billing change plan: bad form host=%q err=%v", r.Host, err)
		h.fail(w, r, "billing.change_failed")
		return
	}
	res, err := tenantself.ChangeOwnPlan(f.Plan, f.Interval, strings.Join(f.Addons, ","), f.Locations)
	if err != nil || res == nil {
		code := ""
		if res != nil {
			code = res.Code
		}
		logger.Error("billing change plan: apply failed host=%q plan=%q interval=%q code=%q err=%v", r.Host, f.Plan, f.Interval, code, err)
		h.ChangeError(w, r, code)
		return
	}
	if h.After != nil {
		h.After()
	}
	if h.Audit != nil {
		h.Audit(r, "billing_plan_change", map[string]any{"plan": f.Plan, "interval": f.Interval, "addons": f.Addons, "locations": f.Locations, "outcome": res.Outcome, "charged_cents": res.ChargedCents})
	}
	logger.Info("billing change plan: host=%q plan=%q interval=%q outcome=%s charged=%d", r.Host, f.Plan, f.Interval, res.Outcome, res.ChargedCents)
	h.ChangeResult(w, r, res)
}

func (h BillingHooks) base() string {
	if h.Base == "" {
		return "/billing"
	}
	return h.Base
}

func (h BillingHooks) fail(w http.ResponseWriter, r *http.Request, key string) {
	h.Flash(w, r, "error", BillingText(h.Lang(r), key))
	http.Redirect(w, r, h.base(), http.StatusSeeOther)
}

func (h BillingHooks) Portal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, h.base(), http.StatusSeeOther)
		return
	}
	scheme := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") == "http" {
		scheme = "http"
	}
	url, err := tenantself.CreateOwnBillingPortalSession(fmt.Sprintf("%s://%s%s", scheme, r.Host, h.base()))
	if err != nil {
		logger.Error("billing portal: session creation failed host=%q err=%v", r.Host, err)
		h.fail(w, r, "billing.portal_failed")
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

func (h BillingHooks) Cancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, h.base(), http.StatusSeeOther)
		return
	}
	undo := r.FormValue("undo") == "1"
	if err := tenantself.CancelOwnSubscription(undo); err != nil {
		logger.Error("billing cancel: failed host=%q undo=%v err=%v", r.Host, undo, err)
		h.fail(w, r, "billing.cancel_failed")
		return
	}
	if h.Audit != nil {
		h.Audit(r, "billing_cancel", map[string]any{"undo": undo})
	}
	logger.Info("billing cancel: host=%q undo=%v", r.Host, undo)
	key := "billing.cancel_scheduled"
	if undo {
		key = "billing.cancel_undone"
	}
	h.Flash(w, r, "success", BillingText(h.Lang(r), key))
	http.Redirect(w, r, h.base(), http.StatusSeeOther)
}

func (h BillingHooks) ChangeResult(w http.ResponseWriter, r *http.Request, res *tenantself.PlanChangeResult) {
	switch res.Outcome {
	case "payment_required":
		if res.PayURL != "" {
			http.Redirect(w, r, res.PayURL, http.StatusSeeOther)
			return
		}
		logger.Error("billing change-plan: payment required but the controller sent no payment page host=%q", r.Host)
		h.fail(w, r, "billing.change_failed")
		return
	case "payment_pending":
		h.Flash(w, r, "success", BillingText(h.Lang(r), "billing.change_payment_pending"))
	case "scheduled":
		h.Flash(w, r, "success", BillingText(h.Lang(r), "billing.change_scheduled"))
	case "cleared":
		h.Flash(w, r, "success", BillingText(h.Lang(r), "billing.change_cleared"))
	default:
		h.Flash(w, r, "success", BillingText(h.Lang(r), "billing.change_applied"))
	}
	http.Redirect(w, r, h.base(), http.StatusSeeOther)
}

func (h BillingHooks) ChangeError(w http.ResponseWriter, r *http.Request, code string) {
	key := "billing.change_failed"
	switch code {
	case "subscription_not_active":
		key = "billing.change_inactive"
	case "plan_currency_mismatch":
		key = "billing.change_currency"
	case "plan_unchanged":
		key = "billing.change_unchanged"
	}
	h.fail(w, r, key)
}

func PreviewFromQuote(q *tenantself.PlanChangeQuote, money MoneyFunc) *BillingPreview {
	return &BillingPreview{
		Amount:      money(q.AmountCents, q.Currency),
		Yearly:      q.Interval == "year",
		DueNow:      money(q.DueNowCents, q.Currency),
		Immediate:   q.Immediate,
		Unchanged:   q.Unchanged,
		HasMethod:   q.HasMethod,
		EffectiveAt: q.EffectiveAt,
	}
}
