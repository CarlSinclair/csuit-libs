package uikit

import (
	"html/template"
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/smartdiscounts"
)

func TestDiscountTemplatesRender(t *testing.T) {
	tpl, err := template.New("").Funcs(FuncMap()).Parse(DiscountTemplates)
	if err != nil {
		t.Fatal(err)
	}
	tr := func(k string) string { return "[" + k + "]" }
	lists := smartdiscounts.FormLists{
		Categories: []smartdiscounts.Option{{ID: "1", Name: "Hair"}},
		Items:      []smartdiscounts.Option{{ID: "7", Name: "Cut", Hint: "SKU7"}},
		Channels:   []string{"pdv", "store"},
		PairSlots:  smartdiscounts.PairSlotList(),
	}
	x := smartdiscounts.Extras{TargetType: smartdiscounts.TargetItem, TargetValue: "7", Rules: []smartdiscounts.Rule{{TriggerType: smartdiscounts.RuleIsStaff}, {TriggerType: smartdiscounts.RuleContains, SubjectType: smartdiscounts.SubjectItem, SubjectValue: "7", Amount: 2}}}
	card := smartdiscounts.CardData{
		Action: "/x", Lists: lists, Stacking: true, CodeOn: true, FullPay: true,
		Rows:  []smartdiscounts.PresetRow{{PresetForm: smartdiscounts.NewPresetForm(5, "Promo", "percentage", 10, &x), Value: 10, Active: true}},
		Blank: smartdiscounts.NewPresetForm(0, "", "amount", 0, nil),
	}
	money := func(c int64) string { return "$" }
	var sb strings.Builder
	for _, name := range []string{"discount_presets_card", "discount_preset_modals"} {
		if err := tpl.ExecuteTemplate(&sb, name, map[string]any{"T": tr, "M": money, "CSRF": "tok", "FA": Attrs("data-swap", ""), "SA": Attrs("data-autosave", "all"), "FlashOK": "ok", "C": card}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	out := sb.String()
	for _, want := range []string{`name="target_item_ids" value="7"`, `data-id="item:7"`, `name="rule_staff"`, `10%`, `require_full_payment`, `name="csrf_token" value="tok"`} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
}
