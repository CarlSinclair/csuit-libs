package smartdiscounts

import (
	"net/url"
	"testing"
)

func cents(s string) int64 {
	if s == "12.50" {
		return 1250
	}
	return 0
}

func TestExtrasFromFormRoundTrip(t *testing.T) {
	f := url.Values{
		"code": {"SAVE"}, "auto_apply": {"0", "1"}, "target_type": {"item"}, "target_item_ids": {"3", "5"},
		"max_uses": {"4"}, "rule_staff": {"1"}, "rule_min_items": {"2"}, "rule_min_value": {"12.50"},
		"rule_channels": {"pdv", "tab"}, "pair_subject_0": {"item:9"}, "pair_qty_0": {"2"}, "pair_subject_1": {"bogus"},
	}
	x := ExtrasFromForm(f, cents)
	if x.TargetValue != "3,5" || !x.AutoApply || x.MaxUses != 4 || len(x.Rules) != 5 {
		t.Fatalf("extras: %+v", x)
	}
	v := ViewOf(KindAmount, 1250, x)
	if !v.RuleStaff || v.RuleMinItems != 2 || v.RuleMinValue != "12.50" || !v.ChannelSet["tab"] || v.Pairs[0].Subject != "item:9" || v.Pairs[0].Qty != 2 || v.Pairs[1].Subject != "" || !v.TargetSet["5"] || v.ValueInput != "12.50" {
		t.Fatalf("view: %+v", v)
	}
}

func TestHistoryRules(t *testing.T) {
	f := url.Values{"hist_rule_set": {"has_booking", "completed"}, "hist_has_booking": {"0", "1"}, "hist_subject_has_booking": {"category:Hair: Cuts"}, "hist_qty_has_booking": {"3"}, "hist_completed": {"0"}}
	x := ExtrasFromForm(f, cents)
	if len(x.Rules) != 1 || x.Rules[0].TriggerType != "has_booking" || x.Rules[0].SubjectValue != "Hair: Cuts" || x.Rules[0].Amount != 3 {
		t.Fatalf("rules: %+v", x.Rules)
	}
	v := ViewOf(KindAmount, 100, x, "has_booking", "completed")
	if v.Hist["has_booking"].Qty != 3 || v.Hist["has_booking"].Subject != "category:Hair: Cuts" {
		t.Fatalf("hist: %+v", v.Hist)
	}
}
