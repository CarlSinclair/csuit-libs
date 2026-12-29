package smartdiscounts

import (
	"fmt"
	"html/template"
	"net/url"
	"strconv"
	"strings"
)

const PairSlots = 2

type PairView struct {
	Subject string
	Qty     int64
}

type FormView struct {
	ValueInput   string
	TargetSet    map[string]bool
	RuleStaff    bool
	RuleMinItems int64
	RuleMinValue string
	RuleChannels string
	ChannelSet   map[string]bool
	Pairs        [PairSlots]PairView
	Hist         map[string]PairView
}

func FormOn(f url.Values, name string) bool {
	for _, v := range f[name] {
		if strings.TrimSpace(v) == "1" {
			return true
		}
	}
	return false
}

func ExtrasFromForm(f url.Values, moneyToCents func(string) int64) Extras {
	e := Extras{
		Code:               f.Get("code"),
		AutoApply:          FormOn(f, "auto_apply"),
		RequireFullPayment: FormOn(f, "require_full_payment"),
		TargetType:         strings.TrimSpace(f.Get("target_type")),
		ValidFrom:          f.Get("valid_from"),
		ValidUntil:         f.Get("valid_until"),
	}
	switch e.TargetType {
	case TargetCategory:
		e.TargetValue = strings.Join(f["target_categories"], ",")
	case TargetItem:
		e.TargetValue = strings.Join(f["target_item_ids"], ",")
	default:
		e.TargetType = TargetAll
	}
	if n, err := strconv.Atoi(strings.TrimSpace(f.Get("max_uses"))); err == nil && n > 0 {
		e.MaxUses = n
	}
	if FormOn(f, "rule_staff") {
		e.Rules = append(e.Rules, Rule{TriggerType: RuleIsStaff})
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(f.Get("rule_min_items")), 10, 64); err == nil && n > 0 {
		e.Rules = append(e.Rules, Rule{TriggerType: RuleMinItems, Amount: n})
	}
	if c := moneyToCents(f.Get("rule_min_value")); c > 0 {
		e.Rules = append(e.Rules, Rule{TriggerType: RuleMinValue, Amount: c})
	}
	if ch := f["rule_channels"]; len(ch) > 0 {
		e.Rules = append(e.Rules, Rule{TriggerType: RuleChannel, SubjectValue: strings.Join(ch, ",")})
	}
	for _, trig := range f["hist_rule_set"] {
		if !FormOn(f, "hist_"+trig) {
			continue
		}
		rule := Rule{TriggerType: trig, Amount: 1}
		if n, err := strconv.ParseInt(strings.TrimSpace(f.Get("hist_qty_"+trig)), 10, 64); err == nil && n > 0 {
			rule.Amount = n
		}
		if kind, id, ok := strings.Cut(strings.TrimSpace(f.Get("hist_subject_"+trig)), ":"); ok && id != "" && (kind == SubjectItem || kind == SubjectCategory) {
			rule.SubjectType, rule.SubjectValue = kind, id
		}
		e.Rules = append(e.Rules, rule)
	}
	for slot := 0; slot < PairSlots; slot++ {
		subject := strings.TrimSpace(f.Get("pair_subject_" + strconv.Itoa(slot)))
		kind, id, ok := strings.Cut(subject, ":")
		if !ok || id == "" || (kind != SubjectItem && kind != SubjectCategory) {
			continue
		}
		qty, _ := strconv.ParseInt(strings.TrimSpace(f.Get("pair_qty_"+strconv.Itoa(slot))), 10, 64)
		if qty < 1 {
			qty = 1
		}
		e.Rules = append(e.Rules, Rule{TriggerType: RuleContains, SubjectType: kind, SubjectValue: id, Amount: qty})
	}
	return e
}

func ViewOf(kind string, value int64, x Extras, history ...string) FormView {
	v := FormView{TargetSet: map[string]bool{}, Hist: map[string]PairView{}}
	isHist := map[string]bool{}
	for _, h := range history {
		isHist[h] = true
	}
	if value == 0 {
		v.ValueInput = ""
	} else if kind == KindPercentage {
		v.ValueInput = strconv.FormatInt(value, 10)
	} else {
		v.ValueInput = fmt.Sprintf("%d.%02d", value/100, value%100)
	}
	for _, id := range strings.Split(x.TargetValue, ",") {
		if id = strings.TrimSpace(id); id != "" {
			v.TargetSet[id] = true
		}
	}
	pairAt := 0
	for _, rl := range x.Rules {
		if isHist[rl.TriggerType] {
			pv := PairView{Qty: rl.Amount}
			if rl.SubjectType != "" {
				pv.Subject = rl.SubjectType + ":" + rl.SubjectValue
			}
			v.Hist[rl.TriggerType] = pv
			continue
		}
		switch rl.TriggerType {
		case RuleIsStaff:
			v.RuleStaff = true
		case RuleMinItems:
			v.RuleMinItems = rl.Amount
		case RuleMinValue:
			v.RuleMinValue = fmt.Sprintf("%d.%02d", rl.Amount/100, rl.Amount%100)
		case RuleContains:
			if pairAt < PairSlots {
				v.Pairs[pairAt] = PairView{Subject: rl.SubjectType + ":" + rl.SubjectValue, Qty: rl.Amount}
				pairAt++
			}
		case RuleChannel:
			v.RuleChannels = rl.SubjectValue
			v.ChannelSet = map[string]bool{}
			for _, k := range strings.Split(rl.SubjectValue, ",") {
				v.ChannelSet[strings.TrimSpace(k)] = true
			}
		}
	}
	return v
}

type Option struct {
	ID   string
	Name string
	Hint string
}

func (o Option) Display() string {
	if o.Hint == "" {
		return o.Name
	}
	return o.Name + " (" + o.Hint + ")"
}

type FormLists struct {
	Categories []Option
	Items      []Option
	Channels   []string
	PairSlots  []int
	History    []string
}

func PairSlotList() []int {
	out := make([]int, PairSlots)
	for i := range out {
		out[i] = i
	}
	return out
}

type PresetForm struct {
	ID                 int64
	Label              string
	Kind               string
	Code               string
	AutoApply          bool
	RequireFullPayment bool
	MaxUses            int
	UsedCount          int
	TargetType         string
	TargetValue        string
	ValidFrom          string
	ValidUntil         string
	FormView
}

func NewPresetForm(id int64, label, kind string, value int64, x *Extras, history ...string) PresetForm {
	f := PresetForm{ID: id, Label: label, Kind: kind}
	var ex Extras
	if x != nil {
		ex = *x
		f.Code, f.AutoApply, f.RequireFullPayment, f.MaxUses, f.UsedCount = ex.Code, ex.AutoApply, ex.RequireFullPayment, ex.MaxUses, ex.UsedCount
		f.TargetType, f.TargetValue, f.ValidFrom, f.ValidUntil = ex.TargetType, ex.TargetValue, ex.ValidFrom, ex.ValidUntil
	}
	f.FormView = ViewOf(kind, value, ex, history...)
	return f
}

type PresetRow struct {
	PresetForm
	Value  int64
	Active bool
}

type CardData struct {
	Action    string
	Rows      []PresetRow
	Blank     PresetForm
	Lists     FormLists
	Stacking  bool
	LoadError bool
	// Lock stands in for all of it while the business does not have the module.
	Lock    template.HTML
	FullPay bool
}
