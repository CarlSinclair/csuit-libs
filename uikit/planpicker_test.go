package uikit

import (
	"strings"
	"testing"
)

func TestRenderPlanPicker(t *testing.T) {
	v := PickerView{
		Lang: "en", Currency: "USD", Interval: "month", Action: "/signup", ID: "pp",
		Plans: []PickerPlan{
			{Key: "basic", Name: "Basic", MonthlyCents: 4900, AnnualCents: 49000, SaveCents: 9800, Features: []PickerFeature{{Label: "Combos"}},
				Addons: []PickerAddon{{Key: "finance", Label: "Finance", MonthlyCents: 2900, AnnualCents: 29000}},
				Unit:   &PickerUnit{Field: "locations", Label: "Locations", MonthlyCents: 1000, AnnualCents: 10000, Included: 1, Value: 1}},
			{Key: "pro", Name: "Pro", Featured: true, MonthlyCents: 19900, AnnualCents: 199000, Inherits: "Basic", Limits: []PickerLimit{{Key: "max_providers", Value: 0}}},
		},
	}
	out := string(RenderPlanPicker(v))
	for _, want := range []string{"Everything in Basic, plus:", "Most popular", "Unlimited providers", `class="tswitch-input" id="pp-0-sw-finance" name="addons" value="finance" form="pp-0"`, `name="locations"`, "98.00 per year", "ui-planpicker.js"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output", want)
		}
	}
	if strings.Contains(out, "style=") || strings.Contains(out, "onclick") {
		t.Errorf("inline style or handler in output")
	}
}

func TestRenderPlanPickerSharedAddonsAndShowAll(t *testing.T) {
	v := PickerView{
		Lang: "en", Currency: "USD", Interval: "month", ID: "pp", ShowFeatures: 2, Footnote: "* Needs CTrends",
		Plans: []PickerPlan{
			{Key: "a", Name: "A", MonthlyCents: 1000, AnnualCents: 10000, IncludesAddons: "fin", Features: []PickerFeature{{Label: "One"}, {Label: "Two"}, {Label: "Three"}}},
			{Key: "b", Name: "B", MonthlyCents: 2000, AnnualCents: 20000},
		},
		SharedAddons: []PickerAddon{{Key: "fin", Label: "Finance", MonthlyCents: 500, AnnualCents: 5000, Info: "fin", Covers: "tax"}},
		Infos: []PickerInfo{{Key: "fin", Label: "Finance", Tagline: "Know your numbers", Media: []Demo{{Video: "/v/fin.webm"}, {Poster: "/v/fin-2.jpg"}}, Parts: []PickerInfo{
			{Key: "tax", Label: "Taxes", Tagline: "Filed for you", Media: []Demo{{Video: "/v/tax.webm"}}}, {Key: "led", Label: "Ledger", Tagline: "Every cent"}}}},
	}
	out := string(RenderPlanPicker(v))
	for _, want := range []string{"Show all features", "Three", "data-pp-shared", `href="#pp-ad-fin"`, `<dialog class="pp-modal" id="pp-ad-fin"`, "Know your numbers", `src="/v/fin.webm"`, `data-covers="tax"`, `<details class="pp-part"><summary><strong>Taxes</strong><span>Filed for you</span>`, `src="/v/tax.webm"`, `<div class="pp-part"><strong>Ledger</strong>`, `title="What Finance includes"`, `data-includes="fin"`, "* Needs CTrends", "Add-ons for any plan"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(out, `name="addons"`) != 0 {
		t.Errorf("shared add-ons must not be bound to a card form")
	}
}
