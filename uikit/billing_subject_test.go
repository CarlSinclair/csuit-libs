package uikit

import (
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/tenantself"
)

func TestRenderBillingSubjectOptions(t *testing.T) {
	page := BillingPage{
		Lang:     "en",
		CSRF:     "tok",
		Base:     "/billing",
		Status:   &tenantself.SubscriptionStatus{Plan: "monthly", Status: "active", HasPortal: true},
		Hidden:   []BillingField{{Name: "bot_id", Value: "42"}},
		NoCancel: true,
		Invoices: []BillingInvoice{{Date: "2026-12-01", Method: "card", Amount: "$5.00", Status: "paid", ReceiptURL: "/billing/receipt?bot_id=42&payment_id=7"}},
	}
	head := string(RenderBilling(page))
	if !strings.Contains(head, `name="bot_id" value="42"`) {
		t.Errorf("head is missing the subject hidden field: %s", head)
	}
	if strings.Contains(head, "/billing/cancel") {
		t.Errorf("NoCancel still renders a cancel form")
	}
	inv := string(RenderBillingInvoices(page))
	if !strings.Contains(inv, `href="/billing/receipt?bot_id=42&amp;payment_id=7"`) || !strings.Contains(inv, "Receipt") {
		t.Errorf("invoice receipt link missing: %s", inv)
	}
	page.Status.Status = "comp"
	if !strings.Contains(string(RenderBilling(page)), "Complimentary") {
		t.Errorf("comp status badge missing")
	}
	page.NoCancel = false
	page.Status.Status = "active"
	if !strings.Contains(string(RenderBilling(page)), "/billing/cancel") {
		t.Errorf("cancel form missing when NoCancel is false")
	}
}
