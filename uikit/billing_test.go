package uikit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/tenantself"
)

func TestRenderBilling(t *testing.T) {
	p := BillingPage{Lang: "en", CSRF: "tok", Amount: "$10.00", Status: &tenantself.SubscriptionStatus{Plan: "monthly", Status: "active", CurrentPeriodEnd: "2026-12-30", CanceledAt: ""}}
	p.Invoices = []BillingInvoice{{Date: "2026-11-01", Method: "card", Amount: "$10.00", Status: "paid"}}
	p.Preview = &BillingPreview{Name: "Pro", Amount: "$20.00", Immediate: true, DueNow: "$5.00", Fields: []BillingField{{"plan", "pro"}}}
	head := string(RenderBilling(p))
	for _, want := range []string{"badge-success", `action="/billing/portal"`, `data-confirm=`, `name="plan" value="pro"`, "Due now", "tok"} {
		if !strings.Contains(head, want) {
			t.Errorf("head missing %q", want)
		}
	}
	inv := string(RenderBillingInvoices(p))
	if !strings.Contains(inv, "2026-11-01") {
		t.Errorf("invoices missing row: %s", inv)
	}
	p.Status.CanceledAt = "2026-12-30"
	if !strings.Contains(string(RenderBilling(p)), `name="undo" value="1"`) {
		t.Error("undo form missing when cancellation pending")
	}
	p.LoadError = true
	if strings.Contains(string(RenderBillingInvoices(p)), "<table") {
		t.Error("invoices rendered on load error")
	}
	if BillingText("pt-BR", "billing.title") == "" {
		t.Error("empty text")
	}
}

func TestFreePlanIsAPlan(t *testing.T) {
	got := string(RenderBilling(BillingPage{Lang: "en", CSRF: "tok", Status: &tenantself.SubscriptionStatus{CatalogPlan: "professional"}, PlanName: "Professional"}))
	if strings.Contains(got, BillingText("en", "billing.none")) || !strings.Contains(got, BillingText("en", "billing.status_comp")) {
		t.Errorf("a plan without a payment is shown as none: %s", got)
	}
	if strings.Contains(got, `action="/billing/cancel"`) {
		t.Error("nothing to cancel on a free plan")
	}
}

func TestChangeErrorKeys(t *testing.T) {
	cases := map[string]string{
		"subscription_not_active": "billing.change_inactive",
		"plan_currency_mismatch":  "billing.change_currency",
		"plan_unchanged":          "billing.change_unchanged",
		"billing_error":           "billing.change_failed",
		"":                        "billing.change_failed",
	}
	for code, key := range cases {
		var got string
		h := BillingHooks{Lang: func(*http.Request) string { return "en" }, Flash: func(_ http.ResponseWriter, _ *http.Request, kind, text string) { got = kind + ":" + text }}
		h.ChangeError(httptest.NewRecorder(), httptest.NewRequest("POST", "/billing", nil), code)
		if want := "error:" + BillingText("en", key); got != want {
			t.Errorf("%q: got %q, want %q", code, got, want)
		}
	}
}
