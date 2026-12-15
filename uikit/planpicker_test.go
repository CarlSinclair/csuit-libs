package uikit

import (
	"strings"
	"testing"
)

func TestRenderPlanPicker(t *testing.T) {
	v := PickerView{
		Lang: "en", Currency: "USD", Interval: "month", Currencies: []string{"BRL", "USD"}, Action: "/signup", ID: "pp",
		Plans: []PickerPlan{
			{Key: "basic", Name: "Basic", MonthlyCents: 4900, AnnualCents: 49000, SaveCents: 9800, Features: []PickerFeature{{Label: "Combos"}},
				Addons: []PickerAddon{{Key: "finance", Label: "Finance", MonthlyCents: 2900, AnnualCents: 29000}},
				Unit:   &PickerUnit{Field: "locations", Label: "Locations", MonthlyCents: 1000, AnnualCents: 10000, Included: 1, Value: 1}},
			{Key: "pro", Name: "Pro", Featured: true, MonthlyCents: 19900, AnnualCents: 199000, Inherits: "Basic", Limits: []PickerLimit{{Key: "max_providers", Value: 0}}},
		},
	}
	out := string(RenderPlanPicker(v))
	for _, want := range []string{"Everything in Basic, plus:", "Most popular", "Unlimited providers", `name="addons" value="finance" form="pp-0"`, `name="locations"`, "98.00 per year", "BRL", "ui-planpicker.js"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output", want)
		}
	}
	if strings.Contains(out, "style=") || strings.Contains(out, "onclick") {
		t.Errorf("inline style or handler in output")
	}
}
