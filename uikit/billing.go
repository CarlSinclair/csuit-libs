package uikit

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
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
	Limits                    map[string]int
	Warning                   *BillingWarning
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
	Limits      map[string]int
	Warning     *BillingWarning
}

// BillingWarning tells the payer what a plan change would cost them in data,
// with a link to save it first. Blocked refuses the change.
type BillingWarning struct {
	Text, Href, Label string
	Blocked           bool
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
	// ModuleLabel names a module in the page language; the module's own label
	// is used when it returns "".
	ModuleLabel func(m tenantself.Module) string
	Money       MoneyFunc
	// Source is whose billing the page shows; the calling tenant's when nil.
	Source BillingSource
	// ReceiptHref links an invoice to its receipt; no link when nil or "".
	ReceiptHref func(inv tenantself.InvoiceRecord) string
}

// BillingSource is one subscriber's own billing. The default is the calling
// tenant's, over the bootstrap socket; a product that bills something other
// than a tenant (CBots bills each bot) supplies its own. Quote and Change
// return a value carrying the refusal code along with the error.
type BillingSource interface {
	Status() (*tenantself.SubscriptionStatus, error)
	Invoices() ([]tenantself.InvoiceRecord, error)
	Quote(plan, interval, addonsCSV string, locations int) (*tenantself.PlanChangeQuote, error)
	Change(plan, interval, addonsCSV string, locations int) (*tenantself.PlanChangeResult, error)
	Portal(returnURL string) (string, error)
	Cancel(undo bool) error
}

type ownBilling struct{}

func (ownBilling) Status() (*tenantself.SubscriptionStatus, error) {
	return tenantself.GetOwnSubscriptionStatus()
}

func (ownBilling) Invoices() ([]tenantself.InvoiceRecord, error) { return tenantself.GetOwnInvoices() }

func (ownBilling) Quote(plan, interval, addonsCSV string, locations int) (*tenantself.PlanChangeQuote, error) {
	return tenantself.QuoteOwnPlanChange(plan, interval, addonsCSV, locations)
}

func (ownBilling) Change(plan, interval, addonsCSV string, locations int) (*tenantself.PlanChangeResult, error) {
	return tenantself.ChangeOwnPlan(plan, interval, addonsCSV, locations)
}

func (ownBilling) Portal(returnURL string) (string, error) {
	return tenantself.CreateOwnBillingPortalSession(returnURL)
}

func (ownBilling) Cancel(undo bool) error { return tenantself.CancelOwnSubscription(undo) }

func billingSource(s BillingSource) BillingSource {
	if s == nil {
		return ownBilling{}
	}
	return s
}

type billingView struct {
	BillingPage
	T func(string) string
}

func (p BillingPage) moduleName(m tenantself.Module) string {
	if p.ModuleLabel != nil {
		if s := p.ModuleLabel(m); s != "" {
			return s
		}
	}
	if m.Label != "" {
		return m.Label
	}
	return titleCase(humanizeKey(m.Key))
}

// namePreviewModules lists the add-ons of a previewed change by name when the
// app did not name them itself.
func (p BillingPage) namePreviewModules() {
	if p.Preview == nil || p.Status == nil || len(p.Preview.Lines) > 0 {
		return
	}
	for _, f := range p.Preview.Fields {
		if f.Name != "addons" {
			continue
		}
		for _, k := range strings.Split(f.Value, ",") {
			for _, m := range p.Status.Modules {
				if m.Key == k {
					p.Preview.Lines = append(p.Preview.Lines, p.moduleName(m))
				}
			}
		}
	}
}

type billingModuleRow struct {
	tenantself.Module
	Name, Price string
	Fields      []BillingField
}

func (b billingView) HasModules() bool {
	return !b.LoadError && b.Subscribed() && (len(b.Status.Modules) > 0 || b.Status.ModulesError)
}

func (b billingView) ModulesLocked() bool {
	return b.Status.Pending != nil
}

func (b billingView) ModuleRows() []billingModuleRow {
	rows := make([]billingModuleRow, 0, len(b.Status.Modules))
	for _, m := range b.Status.Modules {
		row := billingModuleRow{Module: m, Name: b.moduleName(m)}
		if m.Cents > 0 && b.Money != nil {
			key := "billing.per_month"
			if m.Interval == "year" {
				key = "billing.per_year"
			}
			row.Price = b.Money(m.Cents, m.Currency) + " / " + b.T(key)
		}
		if m.CanAdd || m.CanRemove {
			row.Fields = []BillingField{{"plan", b.Status.CatalogPlan}, {"interval", m.Interval}, {"addons", m.ChangeAddons}}
		}
		rows = append(rows, row)
	}
	return rows
}

// BackHref is the page itself, with the fields that say whose billing it is.
func (b billingView) BackHref() string {
	if len(b.Hidden) == 0 {
		return b.Base
	}
	q := url.Values{}
	for _, f := range b.Hidden {
		q.Set(f.Name, f.Value)
	}
	return b.Base + "?" + q.Encode()
}

// Subscribed is whether the account is on a plan, paid for here or not.
func (b billingView) Subscribed() bool {
	return b.Status != nil && (b.Status.Plan != "" || b.Status.CatalogPlan != "")
}

// Free is a plan nothing is charged for: it has no price, no period and no payment to manage.
func (b billingView) Free() bool { return b.Status.Plan == "" }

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
<div class="form-group"><label>{{call .T "billing.plan"}}</label><div>{{if .PlanName}}{{.PlanName}}{{if not .Free}} - {{end}}{{end}}{{if eq .Status.Plan "annual"}}{{call .T "billing.annual"}}{{else if eq .Status.Plan "monthly"}}{{call .T "billing.monthly"}}{{else}}{{.Status.Plan}}{{end}}</div></div>
<div class="form-group"><label>{{call .T "billing.status"}}</label><div>{{if and .Free (not .Status.Status)}}<span class="badge badge-secondary">{{call .T "billing.status_comp"}}</span>{{else if eq .Status.Status "active"}}<span class="badge badge-success">{{call .T "billing.status_active"}}</span>{{else if eq .Status.Status "past_due"}}<span class="badge badge-danger">{{call .T "billing.status_past_due"}}</span>{{else if eq .Status.Status "suspended"}}<span class="badge badge-danger">{{call .T "billing.status_suspended"}}</span>{{else if eq .Status.Status "comp"}}<span class="badge badge-secondary">{{call .T "billing.status_comp"}}</span>{{else if eq .Status.Status "canceled"}}<span class="badge badge-secondary">{{call .T "billing.status_canceled"}}</span>{{else}}<span class="badge badge-secondary">{{.Status.Status}}</span>{{end}}</div></div>
{{if not .Free}}<div class="form-group"><label>{{call .T "billing.amount"}}</label><div>{{.Amount}}</div></div>{{end}}
{{if .Status.CurrentPeriodEnd}}<div class="form-group"><label>{{call .T "billing.renews"}}</label><div><time data-local-time="short" datetime="{{.Status.CurrentPeriodEnd}}">{{.Status.CurrentPeriodEnd}}</time></div></div>{{end}}
{{if .Status.StartedAt}}<div class="form-group"><label>{{call .T "billing.started"}}</label><div><time data-local-time="short" datetime="{{.Status.StartedAt}}">{{.Status.StartedAt}}</time></div></div>{{end}}
</div>
{{if eq .Status.Status "past_due"}}<p class="alert alert-error mt-20">{{call .T "billing.past_due_note"}}</p>{{end}}
{{if not .Free}}<div class="billing-actions mt-20">
<form method="POST" action="{{.Base}}/portal"><input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit" class="btn">{{if .Status.HasPortal}}{{call .T "billing.manage"}}{{else}}{{call .T "billing.pay_now"}}{{end}}</button></form>
{{if .CanCancel}}{{if .Status.CanceledAt}}<p class="opacity-70 mb-0">{{call .T "billing.cancel_pending"}} <time data-local-time="short" datetime="{{.Status.CanceledAt}}">{{.Status.CanceledAt}}</time></p>
<form method="POST" action="{{.Base}}/cancel"><input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="hidden" name="undo" value="1"><button type="submit" class="btn btn-secondary">{{call .T "billing.undo_cancel"}}</button></form>
{{else}}<form method="POST" action="{{.Base}}/cancel" data-confirm="{{call .T "billing.cancel_confirm"}}"><input type="hidden" name="csrf_token" value="{{.CSRF}}">{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit" class="btn btn-danger">{{call .T "billing.cancel"}}</button></form>{{end}}{{end}}
</div>
<p class="opacity-70 mt-10 billing-note">{{if .AutoRenew}}{{call .T "billing.auto_renew_note"}}{{else}}{{call .T "billing.manual_renew_note"}}{{end}}</p>{{end}}
</div>
{{with .Pending}}<div class="card mt-20"><h2 class="mt-0">{{call $.T "billing.scheduled_title"}}</h2>
{{with .Warning}}<div class="alert {{if .Blocked}}alert-error{{else}}alert-warning{{end}}" role="alert">{{.Text}} <a href="{{.Href}}">{{.Label}}</a></div>{{end}}
<p>{{call $.T "billing.scheduled_body"}}: <strong>{{.Name}}</strong>, {{.Amount}}, <time data-local-time="short" datetime="{{.EffectiveAt}}">{{.EffectiveAt}}</time></p>
<form method="POST" action="{{$.ChangeAction}}"><input type="hidden" name="csrf_token" value="{{$.CSRF}}">{{range $.Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}{{range .Withdraw}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit" class="btn btn-secondary btn-sm">{{call $.T "billing.scheduled_cancel"}}</button></form></div>{{end}}
{{with .Preview}}<div class="modal js-open" id="billing-preview"><a href="{{$.BackHref}}" class="modal-close-overlay" aria-label="{{call $.T "billing.preview_back"}}"></a><div class="modal-content" data-over><a href="{{$.BackHref}}" class="close-x" aria-label="{{call $.T "billing.preview_back"}}">&times;</a><h2 class="mt-0">{{call $.T "billing.preview_title"}}</h2>
<p><strong>{{.Name}}</strong>{{range .Lines}} + {{.}}{{end}}</p>
<p>{{.Amount}} / {{if .Yearly}}{{call $.T "billing.per_year"}}{{else}}{{call $.T "billing.per_month"}}{{end}}</p>
{{with .Warning}}<div class="alert {{if .Blocked}}alert-error{{else}}alert-warning{{end}}" role="alert">{{.Text}} <a href="{{.Href}}">{{.Label}}</a></div>{{end}}
{{if .Unchanged}}<p>{{call $.T "billing.preview_withdraw"}}</p>
{{else if .Immediate}}<p>{{call $.T "billing.preview_due_now"}}: <strong>{{.DueNow}}</strong></p><p class="opacity-70 billing-note">{{if .HasMethod}}{{call $.T "billing.preview_charge_method"}}{{else}}{{call $.T "billing.preview_charge_page"}}{{end}}</p>
{{else}}<p>{{call $.T "billing.preview_starts"}}: <time data-local-time="short" datetime="{{.EffectiveAt}}">{{.EffectiveAt}}</time></p><p class="opacity-70 billing-note">{{call $.T "billing.preview_no_credit"}}</p>{{end}}
<form method="POST" action="{{$.ChangeAction}}" class="billing-actions mt-20"><input type="hidden" name="csrf_token" value="{{$.CSRF}}">{{range $.Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}{{range .Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}{{if not (and .Warning .Warning.Blocked)}}<button type="submit" class="btn">{{call $.T "billing.preview_confirm"}}</button>{{end}}<a href="{{$.BackHref}}" class="btn btn-secondary" data-over-close>{{call $.T "billing.preview_back"}}</a></form></div></div>{{end}}
{{end}}
{{end}}

{{define "billing_change"}}<p class="mt-20"><a href="#modal-change-plan" class="btn">{{.Label}}</a></p>
<div id="modal-change-plan" class="modal"><a href="#" class="modal-close-overlay" aria-label="{{.Close}}"></a><div class="modal-content modal-wide"><a href="#" class="close-x" aria-label="{{.Close}}">&times;</a><h2 class="mt-0">{{.Label}}</h2>{{if .Intro}}<p class="opacity-80">{{.Intro}}</p>{{end}}{{.Picker}}</div></div>{{end}}

{{define "billing_modules"}}{{if .HasModules}}<div class="card mt-20"><h2 class="mt-0">{{call .T "billing.modules_title"}}</h2>
{{if .Status.ModulesError}}<p class="opacity-80">{{call .T "billing.modules_load_error"}}</p>
{{else}}<p class="opacity-80">{{call .T "billing.modules_intro"}}</p>
<ul class="module-list">{{range .ModuleRows}}<li><strong>{{.Name}}</strong><a href="/upgrade?feature={{.Key}}" class="module-hint" aria-label="{{.Name}}" title="{{.Name}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-question-mark"></use></svg></a>
{{if .Ending}}<span class="badge badge-warning">{{call $.T "billing.module_ending"}}</span>{{else if eq .Source "plan"}}<span class="badge badge-success">{{call $.T "billing.module_plan"}}</span>{{else if eq .Source "addon"}}<span class="badge badge-success">{{call $.T "billing.module_addon"}}</span>{{else if eq .Source "granted"}}<span class="badge badge-success">{{call $.T "billing.module_granted"}}</span>{{end}}
<span class="module-status">{{if .Price}}{{if or (eq .Source "addon") .CanAdd}}{{.Price}}{{end}}{{end}}{{if .Fields}}<form method="POST" action="{{$.Base}}/change-preview"><input type="hidden" name="csrf_token" value="{{$.CSRF}}">{{range $.Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}{{range .Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit" class="btn btn-sm{{if .CanRemove}} btn-secondary{{end}}" aria-label="{{if .CanRemove}}{{call $.T "billing.module_remove"}}{{else}}{{call $.T "billing.module_add"}}{{end}}: {{.Name}}">{{if .CanRemove}}{{call $.T "billing.module_remove"}}{{else}}{{call $.T "billing.module_add"}}{{end}}</button></form>{{else if not .Source}}{{if not $.ModulesLocked}}<a href="/upgrade?feature={{.Key}}" class="btn btn-sm">{{call $.T "billing.module_unlock"}}</a>{{end}}{{end}}</span></li>{{end}}</ul>
{{if .ModulesLocked}}<p class="opacity-70 billing-note">{{call .T "billing.modules_locked"}}</p>{{end}}{{end}}</div>{{end}}{{end}}

{{define "billing_invoices"}}{{if not .LoadError}}<div class="card mt-20"><h2 class="mt-0">{{call .T "billing.invoices_title"}}</h2>
{{if .InvoiceError}}<p class="opacity-80">{{call .T "billing.invoices_load_error"}}</p>
{{else if not .Invoices}}<p class="opacity-80">{{call .T "billing.invoices_empty"}}</p>
{{else}}<div class="table-scroll"><table class="w-100"><thead><tr><th>{{call .T "billing.inv_date"}}</th><th>{{call .T "billing.inv_method"}}</th><th>{{call .T "billing.amount"}}</th><th>{{call .T "billing.status"}}</th><th></th></tr></thead><tbody>
{{range .Invoices}}<tr><td><time data-local-time="short" datetime="{{.Date}}">{{.Date}}</time></td><td>{{.Method}}</td><td>{{.Amount}}</td><td>{{.Status}}</td><td>{{if .PayURL}}<a href="{{.PayURL}}" class="btn btn-sm" target="_blank" rel="noopener">{{call $.T "billing.inv_pay"}}</a>{{end}}{{if .ReceiptURL}}<a href="{{.ReceiptURL}}" class="btn btn-sm" target="_blank" rel="noopener noreferrer">{{call $.T "billing.inv_receipt"}}</a>{{end}}</td></tr>{{end}}
</tbody></table></div>{{end}}</div>{{end}}{{end}}
`

var billingTmpl = template.Must(template.New("billing").Parse(billingTemplate))

// RenderPlanChange is the button that opens the plan picker over the billing page.
// It reads "Change plan" when label is empty.
func RenderPlanChange(lang, label, intro string, picker template.HTML) template.HTML {
	if picker == "" {
		return ""
	}
	if label == "" {
		label = BillingText(lang, "billing.change_plan")
	}
	var b bytes.Buffer
	if err := billingTmpl.ExecuteTemplate(&b, "billing_change", struct {
		Label, Intro, Close string
		Picker              template.HTML
	}{label, intro, BillingText(lang, "upsell.close"), picker}); err != nil {
		logger.Error("uikit: plan change render failed: %v", err)
		return picker
	}
	return template.HTML(b.String())
}

func RenderBilling(p BillingPage) template.HTML { return renderBilling(p, "billing_head") }

func RenderBillingInvoices(p BillingPage) template.HTML { return renderBilling(p, "billing_invoices") }

// RenderBillingModules is the module section: what the tenant has, and the
// add-ons it can buy or drop. It is empty for a product without modules.
func RenderBillingModules(p BillingPage) template.HTML { return renderBilling(p, "billing_modules") }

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
	src := billingSource(p.Source)
	st, err := src.Status()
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
	p.Money = money
	p.Amount = money(st.AmountCents, st.Currency)
	if st.Pending != nil {
		p.Pending = &BillingPending{Limits: st.Pending.Limits, Amount: money(st.Pending.AmountCents, st.Currency), EffectiveAt: st.Pending.EffectiveAt, Name: st.Pending.CatalogPlan, Withdraw: []BillingField{{"plan", st.CatalogPlan}, {"interval", st.Interval}, {"addons", st.Addons}}}
		if st.Locations > 0 {
			p.Pending.Withdraw = append(p.Pending.Withdraw, BillingField{"locations", strconv.Itoa(st.Locations)})
		}
	}
	invs, err := src.Invoices()
	if err != nil {
		logger.Error("uikit: billing invoice history lookup failed: %v", err)
		p.InvoiceError = true
		return
	}
	for _, inv := range invs {
		row := BillingInvoice{Date: inv.Date, Method: inv.Method, Amount: money(inv.AmountCents, inv.Currency), Status: inv.Status, PayURL: inv.PayURL}
		if p.ReceiptHref != nil {
			row.ReceiptURL = p.ReceiptHref(inv)
		}
		p.Invoices = append(p.Invoices, row)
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
	// Warn is BillingMountOptions.Warn; a blocked warning refuses the change.
	Warn func(r *http.Request, limits map[string]int) *BillingWarning
	// Source is BillingPage.Source.
	Source BillingSource
	// Back is where a finished or refused action returns to; Base when empty.
	Back string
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
	q, err := billingSource(h.Source).Quote(f.Plan, f.Interval, strings.Join(f.Addons, ","), f.Locations)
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
		st, serr := billingSource(h.Source).Status()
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
	if h.Warn != nil {
		q, err := billingSource(h.Source).Quote(f.Plan, f.Interval, strings.Join(f.Addons, ","), f.Locations)
		if err != nil || q == nil {
			code := ""
			if q != nil {
				code = q.Code
			}
			logger.Error("billing change plan: limit check quote failed host=%q plan=%q code=%q err=%v", r.Host, f.Plan, code, err)
			h.ChangeError(w, r, code)
			return
		}
		if !q.Unchanged {
			if warning := h.Warn(r, q.Limits); warning != nil && warning.Blocked {
				logger.Warn("billing change plan: blocked host=%q plan=%q: %s", r.Host, f.Plan, warning.Text)
				h.Flash(w, r, "error", warning.Text)
				http.Redirect(w, r, h.base(), http.StatusSeeOther)
				return
			}
		}
	}
	res, err := billingSource(h.Source).Change(f.Plan, f.Interval, strings.Join(f.Addons, ","), f.Locations)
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
	if h.Back != "" {
		return h.Back
	}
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
	url, err := billingSource(h.Source).Portal(fmt.Sprintf("%s://%s%s", scheme, r.Host, h.base()))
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
	if err := billingSource(h.Source).Cancel(undo); err != nil {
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
		Limits:      q.Limits,
	}
}
