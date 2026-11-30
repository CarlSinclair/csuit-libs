package smartdiscounts

import (
	"errors"
	"testing"
	"time"
)

func testEngine(stacking bool, numericCategories bool) *Engine {
	return New(Config{
		ModuleAllowed:     func() bool { return true },
		Stacking:          func() bool { return stacking },
		Location:          func() *time.Location { return time.UTC },
		NumericCategories: numericCategories,
		ExtraTriggers:     map[string]bool{"has_booking": true},
		ExtraRule: func(r Rule, cart Cart) (bool, error) {
			flag, _ := cart.Ctx.(bool)
			return flag, nil
		},
	})
}

func TestNormalizeCode(t *testing.T) {
	if got := NormalizeCode("  save10 "); got != "SAVE10" {
		t.Fatalf("got %q", got)
	}
}

func TestValidateTargets(t *testing.T) {
	numeric := testEngine(false, true)
	named := testEngine(false, false)

	x := Extras{TargetType: TargetItem, TargetValue: "3, 1"}
	if err := numeric.validate(&x); err != nil || x.TargetValue != "3,1" {
		t.Fatalf("item ids: err=%v value=%q", err, x.TargetValue)
	}
	x = Extras{TargetType: TargetItem, TargetValue: "x"}
	if err := numeric.validate(&x); !errors.Is(err, ErrTargetInvalid) {
		t.Fatalf("non numeric item: %v", err)
	}
	x = Extras{TargetType: TargetCategory, TargetValue: "4,0"}
	if err := numeric.validate(&x); !errors.Is(err, ErrTargetInvalid) {
		t.Fatalf("zero category id: %v", err)
	}
	x = Extras{TargetType: TargetCategory, TargetValue: " Hair ,Nails"}
	if err := named.validate(&x); err != nil || x.TargetValue != "hair,nails" {
		t.Fatalf("named categories: err=%v value=%q", err, x.TargetValue)
	}
	x = Extras{TargetType: TargetAll, TargetValue: "junk"}
	if err := numeric.validate(&x); err != nil || x.TargetValue != "" {
		t.Fatalf("all clears value: err=%v value=%q", err, x.TargetValue)
	}
	x = Extras{TargetType: "bogus"}
	if err := numeric.validate(&x); !errors.Is(err, ErrTargetInvalid) {
		t.Fatalf("unknown target: %v", err)
	}
}

func TestValidateCodeAndDates(t *testing.T) {
	e := testEngine(false, true)
	x := Extras{TargetType: TargetAll, Code: "save10"}
	if err := e.validate(&x); err != nil || x.Code != "SAVE10" {
		t.Fatalf("code: err=%v code=%q", err, x.Code)
	}
	x = Extras{TargetType: TargetAll, Code: "ab"}
	if err := e.validate(&x); !errors.Is(err, ErrCodeFormat) {
		t.Fatalf("short code: %v", err)
	}
	x = Extras{TargetType: TargetAll, ValidFrom: "2026-01-02T10:00", ValidUntil: "2026-01-01T10:00"}
	if err := e.validate(&x); !errors.Is(err, ErrDatesInvalid) {
		t.Fatalf("reversed dates: %v", err)
	}
	x = Extras{TargetType: TargetAll, ValidFrom: "tomorrow"}
	if err := e.validate(&x); !errors.Is(err, ErrDatesInvalid) {
		t.Fatalf("bad date format: %v", err)
	}
	x = Extras{TargetType: TargetAll, MaxUses: -4}
	if err := e.validate(&x); err != nil || x.MaxUses != 0 {
		t.Fatalf("negative max uses: err=%v uses=%d", err, x.MaxUses)
	}
}

func TestValidateRules(t *testing.T) {
	e := testEngine(false, true)
	rules := func(r ...Rule) Extras { return Extras{TargetType: TargetAll, Rules: r} }

	x := rules(Rule{TriggerType: RuleMinItems, Amount: 0})
	if err := e.validate(&x); !errors.Is(err, ErrRuleInvalid) {
		t.Fatalf("min_items zero: %v", err)
	}
	x = rules(Rule{TriggerType: RuleMinValue, Amount: 5000, SubjectType: "item", SubjectValue: "9"})
	if err := e.validate(&x); err != nil || x.Rules[0].SubjectType != "" || x.Rules[0].SubjectValue != "" {
		t.Fatalf("min_value clears subject: err=%v rule=%+v", err, x.Rules[0])
	}
	x = rules(Rule{TriggerType: RuleChannel, SubjectValue: " WIDGET, calendar"})
	if err := e.validate(&x); err != nil || x.Rules[0].SubjectValue != "widget,calendar" {
		t.Fatalf("channel: err=%v value=%q", err, x.Rules[0].SubjectValue)
	}
	x = rules(Rule{TriggerType: RuleChannel, SubjectValue: "bad key!"})
	if err := e.validate(&x); !errors.Is(err, ErrRuleInvalid) {
		t.Fatalf("bad channel: %v", err)
	}
	x = rules(Rule{TriggerType: RuleChannel, SubjectValue: " , "})
	if err := e.validate(&x); !errors.Is(err, ErrRuleInvalid) {
		t.Fatalf("empty channel: %v", err)
	}
	x = rules(Rule{TriggerType: RuleContains, SubjectType: SubjectItem, SubjectValue: "5", Amount: 0})
	if err := e.validate(&x); err != nil || x.Rules[0].Amount != 1 {
		t.Fatalf("contains default qty: err=%v rule=%+v", err, x.Rules[0])
	}
	x = rules(Rule{TriggerType: RuleContains, SubjectValue: "5"})
	if err := e.validate(&x); !errors.Is(err, ErrRuleInvalid) {
		t.Fatalf("contains without subject type: %v", err)
	}
	x = rules(Rule{TriggerType: RuleContains, SubjectType: SubjectItem, SubjectValue: "5,6"})
	if err := e.validate(&x); !errors.Is(err, ErrRuleInvalid) {
		t.Fatalf("contains with two subjects: %v", err)
	}
	x = rules(Rule{TriggerType: "has_booking", Amount: 2})
	if err := e.validate(&x); err != nil || x.Rules[0].SubjectValue != "" || x.Rules[0].Amount != 2 {
		t.Fatalf("extra trigger without subject: err=%v rule=%+v", err, x.Rules[0])
	}
	x = rules(Rule{TriggerType: "has_booking", SubjectType: SubjectCategory, SubjectValue: "7"})
	if err := e.validate(&x); err != nil || x.Rules[0].Amount != 1 {
		t.Fatalf("extra trigger with category: err=%v rule=%+v", err, x.Rules[0])
	}
	x = rules(Rule{TriggerType: "nonsense"})
	if err := e.validate(&x); !errors.Is(err, ErrRuleInvalid) {
		t.Fatalf("unknown trigger: %v", err)
	}
	x = rules(Rule{TriggerType: RuleIsStaff, Amount: 9, SubjectValue: "z"})
	if err := e.validate(&x); err != nil || x.Rules[0].Amount != 0 || x.Rules[0].SubjectValue != "" {
		t.Fatalf("is_staff cleared: err=%v rule=%+v", err, x.Rules[0])
	}
	many := make([]Rule, MaxRules+1)
	for i := range many {
		many[i] = Rule{TriggerType: RuleIsStaff}
	}
	x = Extras{TargetType: TargetAll, Rules: many}
	if err := e.validate(&x); !errors.Is(err, ErrRuleInvalid) {
		t.Fatalf("too many rules: %v", err)
	}
}

func TestAdvanced(t *testing.T) {
	cases := []struct {
		name string
		d    Discount
		want bool
	}{
		{"plain", Discount{Extras: Extras{TargetType: TargetAll}}, false},
		{"staff rule only", Discount{Extras: Extras{TargetType: TargetAll, Rules: []Rule{{TriggerType: RuleIsStaff}}}}, false},
		{"code", Discount{Extras: Extras{TargetType: TargetAll, Code: "ABC"}}, true},
		{"target", Discount{Extras: Extras{TargetType: TargetItem, TargetValue: "1"}}, true},
		{"dates", Discount{Extras: Extras{TargetType: TargetAll, ValidUntil: "2026-01-01T00:00"}}, true},
		{"pairing", Discount{Extras: Extras{TargetType: TargetAll, Rules: []Rule{{TriggerType: RuleContains}}}}, true},
		{"staff plus min items", Discount{Extras: Extras{TargetType: TargetAll, Rules: []Rule{{TriggerType: RuleIsStaff}, {TriggerType: RuleMinItems}}}}, true},
	}
	for _, c := range cases {
		if got := c.d.Advanced(); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestUsable(t *testing.T) {
	e := testEngine(false, true)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	base := Discount{Active: true, Value: 10, Extras: Extras{TargetType: TargetAll}}

	if !e.Usable(base, now) {
		t.Fatal("plain discount should be usable")
	}
	off := base
	off.Active = false
	if e.Usable(off, now) {
		t.Fatal("inactive discount usable")
	}
	zero := base
	zero.Value = 0
	if e.Usable(zero, now) {
		t.Fatal("zero value discount usable")
	}
	spent := base
	spent.MaxUses, spent.UsedCount = 3, 3
	if e.Usable(spent, now) {
		t.Fatal("exhausted discount usable")
	}
	unlimited := base
	unlimited.MaxUses, unlimited.UsedCount = 0, 999
	if !e.Usable(unlimited, now) {
		t.Fatal("max uses 0 means unlimited")
	}
	future := base
	future.ValidFrom = "2026-06-16T00:00"
	if e.Usable(future, now) {
		t.Fatal("not yet valid discount usable")
	}
	past := base
	past.ValidUntil = "2026-06-15T11:59"
	if e.Usable(past, now) {
		t.Fatal("expired discount usable")
	}
	window := base
	window.ValidFrom, window.ValidUntil = "2026-06-15T00:00", "2026-06-15T23:59"
	if !e.Usable(window, now) {
		t.Fatal("inside window should be usable")
	}
}

func cartOf(lines ...Line) Cart { return Cart{Lines: lines} }

func TestRuleMatches(t *testing.T) {
	e := testEngine(false, true)
	cart := Cart{
		Lines: []Line{
			{ItemID: 1, Categories: []string{"10", "2"}, Qty: 2, TotalCents: 2000},
			{ItemID: 2, Categories: []string{"11"}, Qty: 1, TotalCents: 3000},
		},
		IsStaff: true,
		Channel: "widget",
	}
	check := func(r Rule, want bool) {
		t.Helper()
		got, err := e.ruleMatches(r, cart)
		if err != nil || got != want {
			t.Errorf("%+v: got %v err=%v want %v", r, got, err, want)
		}
	}
	check(Rule{TriggerType: RuleIsStaff}, true)
	check(Rule{TriggerType: RuleMinItems, Amount: 3}, true)
	check(Rule{TriggerType: RuleMinItems, Amount: 4}, false)
	check(Rule{TriggerType: RuleMinValue, Amount: 5000}, true)
	check(Rule{TriggerType: RuleMinValue, Amount: 5001}, false)
	check(Rule{TriggerType: RuleChannel, SubjectValue: "calendar,widget"}, true)
	check(Rule{TriggerType: RuleChannel, SubjectValue: "calendar"}, false)
	check(Rule{TriggerType: RuleContains, SubjectType: SubjectItem, SubjectValue: "2", Amount: 1}, true)
	check(Rule{TriggerType: RuleContains, SubjectType: SubjectItem, SubjectValue: "2", Amount: 2}, false)
	check(Rule{TriggerType: RuleContains, SubjectType: SubjectItem, SubjectValue: "1", Amount: 2}, true)
	check(Rule{TriggerType: RuleContains, SubjectType: SubjectCategory, SubjectValue: "10", Amount: 2}, true)
	check(Rule{TriggerType: RuleContains, SubjectType: SubjectCategory, SubjectValue: "99", Amount: 1}, false)

	if _, err := e.ruleMatches(Rule{TriggerType: "nonsense"}, cart); !errors.Is(err, ErrRuleInvalid) {
		t.Errorf("unknown trigger: %v", err)
	}
	cart.Ctx = true
	check(Rule{TriggerType: "has_booking"}, true)
	cart.Ctx = false
	check(Rule{TriggerType: "has_booking"}, false)

	staffOff := cart
	staffOff.IsStaff = false
	if got, _ := e.ruleMatches(Rule{TriggerType: RuleIsStaff}, staffOff); got {
		t.Error("is_staff matched a non staff cart")
	}
}

func TestPairingRequiresEveryRule(t *testing.T) {
	e := testEngine(false, true)
	d := Discount{Extras: Extras{Rules: []Rule{
		{TriggerType: RuleContains, SubjectType: SubjectItem, SubjectValue: "1", Amount: 1},
		{TriggerType: RuleContains, SubjectType: SubjectCategory, SubjectValue: "20", Amount: 1},
	}}}
	both := cartOf(Line{ItemID: 1, Qty: 1, TotalCents: 100}, Line{ItemID: 5, Categories: []string{"20"}, Qty: 1, TotalCents: 100})
	onlyA := cartOf(Line{ItemID: 1, Qty: 1, TotalCents: 100})
	onlyB := cartOf(Line{ItemID: 5, Categories: []string{"20"}, Qty: 1, TotalCents: 100})
	if ok, err := e.rulesMatch(d, both); err != nil || !ok {
		t.Fatalf("both present: ok=%v err=%v", ok, err)
	}
	if ok, _ := e.rulesMatch(d, onlyA); ok {
		t.Fatal("only A must not match")
	}
	if ok, _ := e.rulesMatch(d, onlyB); ok {
		t.Fatal("only B must not match")
	}
	if ok, err := e.rulesMatch(Discount{}, onlyA); err != nil || !ok {
		t.Fatalf("no rules always match: ok=%v err=%v", ok, err)
	}
}

func TestCandidateEligibility(t *testing.T) {
	all := candidateOf(Discount{Extras: Extras{TargetType: TargetAll}})
	if !all.eligible(Line{ItemID: 1}) {
		t.Fatal("all target should accept any line")
	}
	item := candidateOf(Discount{Extras: Extras{TargetType: TargetItem, TargetValue: "4,7"}})
	if !item.eligible(Line{ItemID: 7}) || item.eligible(Line{ItemID: 8}) {
		t.Fatal("item target mismatch")
	}
	cat := candidateOf(Discount{Extras: Extras{TargetType: TargetCategory, TargetValue: "Hair, 5"}})
	if !cat.eligible(Line{Categories: []string{"x", "hair"}}) {
		t.Fatal("category target should match lowercased key")
	}
	if !cat.eligible(Line{Categories: []string{"5"}}) || cat.eligible(Line{Categories: []string{"6"}}) {
		t.Fatal("category target mismatch")
	}
	if cat.eligible(Line{}) {
		t.Fatal("line without categories matched a category target")
	}
}

func TestSaving(t *testing.T) {
	cases := []struct {
		base  int64
		kind  string
		value float64
		want  int64
	}{
		{1000, KindAmount, 300, 300},
		{200, KindAmount, 300, 200},
		{1000, KindPercentage, 10, 100},
		{1005, KindPercentage, 10, 101},
		{1000, KindPercentage, 150, 1000},
		{0, KindAmount, 100, 0},
		{1000, KindAmount, 0, 0},
		{1000, "bogus", 10, 0},
	}
	for _, c := range cases {
		if got := saving(c.base, c.kind, c.value); got != c.want {
			t.Errorf("saving(%d,%s,%v)=%d want %d", c.base, c.kind, c.value, got, c.want)
		}
	}
}

func twoLineCart() Cart {
	return Cart{Lines: []Line{
		{ItemID: 1, Categories: []string{"a"}, Qty: 1, TotalCents: 1000},
		{ItemID: 2, Categories: []string{"b"}, Qty: 1, TotalCents: 3000},
	}}
}

func run(e *Engine, cands []candidate, cart Cart) Outcome {
	return e.allocate(cands, cart, Outcome{PerLine: make([]int64, len(cart.Lines))})
}

func TestAllocateProportional(t *testing.T) {
	e := testEngine(false, true)
	out := run(e, []candidate{{id: 1, label: "ten", kind: KindPercentage, value: 10}}, twoLineCart())
	if out.TotalCents != 400 || out.PerLine[0] != 100 || out.PerLine[1] != 300 {
		t.Fatalf("outcome %+v", out)
	}
	if len(out.Applied) != 1 || out.Applied[0].ID != 1 || out.Applied[0].Cents != 400 {
		t.Fatalf("applied %+v", out.Applied)
	}
}

func TestAllocateBestOnlyWithoutStacking(t *testing.T) {
	e := testEngine(false, true)
	cands := []candidate{
		{id: 1, label: "flat", kind: KindAmount, value: 500},
		{id: 2, label: "ten", kind: KindPercentage, value: 10},
	}
	out := run(e, cands, twoLineCart())
	if out.TotalCents != 500 || len(out.Applied) != 1 || out.Applied[0].ID != 1 {
		t.Fatalf("outcome %+v", out)
	}
}

func TestAllocateStackingAppliesInTurn(t *testing.T) {
	e := testEngine(true, true)
	cands := []candidate{
		{id: 1, label: "flat", kind: KindAmount, value: 500},
		{id: 2, label: "ten", kind: KindPercentage, value: 10},
	}
	out := run(e, cands, twoLineCart())
	if out.TotalCents != 850 || len(out.Applied) != 2 {
		t.Fatalf("outcome %+v", out)
	}
	if out.PerLine[0]+out.PerLine[1] != out.TotalCents {
		t.Fatalf("per line does not sum to total: %+v", out)
	}
}

func TestAllocateTargetedOnlyEligibleLines(t *testing.T) {
	e := testEngine(false, true)
	c := candidateOf(Discount{ID: 3, Label: "cat", Kind: KindPercentage, Value: 50, Extras: Extras{TargetType: TargetCategory, TargetValue: "a"}})
	out := run(e, []candidate{c}, twoLineCart())
	if out.PerLine[0] != 500 || out.PerLine[1] != 0 || out.TotalCents != 500 {
		t.Fatalf("outcome %+v", out)
	}
}

func TestAllocateNeverExceedsLineTotals(t *testing.T) {
	e := testEngine(false, true)
	out := run(e, []candidate{{id: 1, kind: KindAmount, value: 999999}}, twoLineCart())
	if out.PerLine[0] != 1000 || out.PerLine[1] != 3000 || out.TotalCents != 4000 {
		t.Fatalf("outcome %+v", out)
	}
}

func TestAllocateRoundingSumsToSaving(t *testing.T) {
	e := testEngine(false, true)
	cart := Cart{Lines: []Line{
		{ItemID: 1, Qty: 1, TotalCents: 333},
		{ItemID: 2, Qty: 1, TotalCents: 333},
		{ItemID: 3, Qty: 1, TotalCents: 334},
	}}
	out := run(e, []candidate{{id: 1, kind: KindAmount, value: 100}}, cart)
	var sum int64
	for _, v := range out.PerLine {
		sum += v
	}
	if sum != 100 || out.TotalCents != 100 {
		t.Fatalf("outcome %+v sum=%d", out, sum)
	}
}

func TestAllocateNoEligibleLinesAppliesNothing(t *testing.T) {
	e := testEngine(false, true)
	c := candidateOf(Discount{ID: 3, Kind: KindPercentage, Value: 50, Extras: Extras{TargetType: TargetItem, TargetValue: "99"}})
	out := run(e, []candidate{c}, twoLineCart())
	if out.TotalCents != 0 || len(out.Applied) != 0 {
		t.Fatalf("outcome %+v", out)
	}
}

func TestAnyEligible(t *testing.T) {
	c := candidateOf(Discount{Extras: Extras{TargetType: TargetItem, TargetValue: "2"}})
	if !anyEligible(c, twoLineCart()) {
		t.Fatal("item 2 is in the cart")
	}
	c = candidateOf(Discount{Extras: Extras{TargetType: TargetItem, TargetValue: "42"}})
	if anyEligible(c, twoLineCart()) {
		t.Fatal("item 42 is not in the cart")
	}
}
