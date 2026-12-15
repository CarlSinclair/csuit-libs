package uikit

import (
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/tenantself"
)

func fakeMoney(cents int, cur string) string {
	return cur + " " + strings.TrimSpace(strings.Join([]string{itoa(cents / 100)}, ""))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func TestRenderUpsellFeature(t *testing.T) {
	o := &tenantself.UpsellOffer{Kind: "feature", Key: "finance", LabelKey: "m.finance", Plan: "a", Interval: "month", Currency: "USD",
		Addon:   tenantself.UpsellAddon{Available: true, AddonsCSV: "finance", Cents: 500},
		Upgrade: tenantself.UpsellPlan{Available: true, Key: "b", LabelKey: "plan.b", Cents: 2000, SavingsCents: 4000}}
	html := string(RenderUpsell(UpsellView{Lang: "en", Offer: o, Money: fakeMoney, Hint: "See your sales at a glance.", Label: func(k string) string {
		return map[string]string{"m.finance": "Finance", "plan.b": "Pro"}[k]
	}}))
	for _, want := range []string{"Unlock Finance", "See your sales at a glance.", `name="addons" value="finance"`, `name="plan" value="b"`, "Upgrade to Pro", "Add Finance", "USD 5 / month", "USD 20 / month", "Save USD 40 a year", `action="/billing/change-preview"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	if strings.Contains(html, "<video") {
		t.Errorf("video rendered without a demo asset")
	}
}

func TestRenderUpsellLimit(t *testing.T) {
	o := &tenantself.UpsellOffer{Kind: "limit", Key: "max_providers", Plan: "a", Interval: "year", Currency: "USD", Current: 3,
		Upgrade: tenantself.UpsellPlan{Available: true, Key: "b", LabelKey: "plan.b", Cents: 20000, Limit: 10}}
	html := string(RenderUpsell(UpsellView{Lang: "en", Offer: o, Money: fakeMoney, Label: func(k string) string {
		return map[string]string{"plan.b": "Pro", "limit.max_providers": "providers"}[k]
	}}))
	for _, want := range []string{"You reached your plan limit", "Your plan allows 3 providers. Pro allows 10.", "Upgrade to Pro", "USD 200 / year"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	if strings.Contains(html, "Save ") || strings.Contains(html, "Just ") {
		t.Errorf("limit popup must not offer an add-on or monthly savings: %s", html)
	}
}

func TestSafeBack(t *testing.T) {
	for in, want := range map[string]string{"/a?b=1": "/a?b=1", "//evil.com": "", "https://x": "", "/a\\b": "", "": ""} {
		if got := safeBack(in); got != want {
			t.Errorf("safeBack(%q)=%q want %q", in, got, want)
		}
	}
	if k := safeKey("max_providers"); !k || safeKey("../x") || safeKey("") {
		t.Errorf("safeKey wrong")
	}
}
