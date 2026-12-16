package smartdiscounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	KindAmount     = "amount"
	KindPercentage = "percentage"

	TargetAll      = "all"
	TargetCategory = "category"
	TargetItem     = "item"

	SubjectItem     = "item"
	SubjectCategory = "category"

	RuleIsStaff  = "is_staff"
	RuleMinItems = "min_items"
	RuleMinValue = "min_value"
	RuleChannel  = "channel"
	RuleContains = "contains"

	ModuleKey = "smart_discounts"

	MaxRules = 12
	TimeForm = "2006-01-02T15:04"

	ModeAmount     = "amount"
	ModePercentage = "percentage"
	ModePreset     = "preset"
	ModeCoupon     = "coupon"
)

var (
	ErrCouponInvalid    = errors.New("discounts: coupon invalid")
	ErrCodeTaken        = errors.New("discounts: code already used")
	ErrCodeFormat       = errors.New("discounts: code format")
	ErrRuleInvalid      = errors.New("discounts: rule invalid")
	ErrTargetInvalid    = errors.New("discounts: target invalid")
	ErrDatesInvalid     = errors.New("discounts: dates invalid")
	ErrModuleNotAllowed = errors.New("discounts: advanced discounts are not in this plan")
	ErrNotFound         = errors.New("discounts: not found")

	codeRegexp    = regexp.MustCompile(`^[A-Z0-9_-]{3,64}$`)
	channelRegexp = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
)

type Rule struct {
	ID           int64  `json:"id"`
	DiscountID   int64  `json:"-"`
	TriggerType  string `json:"trigger_type"`
	SubjectType  string `json:"subject_type"`
	SubjectValue string `json:"subject_value"`
	Amount       int64  `json:"amount"`
}

type Extras struct {
	Code               string
	AutoApply          bool
	TargetType         string
	TargetValue        string
	ValidFrom          string
	ValidUntil         string
	MaxUses            int
	UsedCount          int
	RequireFullPayment bool
	Rules              []Rule
}

type Discount struct {
	ID     int64
	Label  string
	Kind   string
	Value  int64
	Active bool
	Extras
}

type Line struct {
	ItemID     int64
	Categories []string
	Qty        int
	TotalCents int64
}

type Cart struct {
	Lines       []Line
	IsStaff     bool
	Channel     string
	Now         time.Time
	Ctx         interface{}
	PricesFinal bool
}

type Spec struct {
	Mode        string
	AmountCents int64
	Percent     float64
	Label       string
	PresetID    int64
	PresetIDs   []int64
	CouponCode  string
	Auto        bool
}

type Applied struct {
	ID    int64
	Label string
	Cents int64
}

type Outcome struct {
	TotalCents int64
	PerLine    []int64
	Applied    []Applied
}

type CouponInfo struct {
	ID    int64
	Label string
	Kind  string
	Value int64
}

type Execer interface {
	Exec(query string, args ...interface{}) (sql.Result, error)
}

type Config struct {
	DB                *sql.DB
	ModuleAllowed     func() bool
	Stacking          func() bool
	Location          func() *time.Location
	NumericCategories bool
	ExtraTriggers     map[string]bool
	ExtraRule         func(r Rule, cart Cart) (bool, error)
	Logf              func(format string, args ...interface{})
}

type Engine struct {
	cfg Config

	mu      sync.Mutex
	autoAt  time.Time
	autoSet []Discount
}

func New(cfg Config) *Engine {
	return &Engine{cfg: cfg}
}

func (e *Engine) logf(format string, args ...interface{}) {
	if e.cfg.Logf != nil {
		e.cfg.Logf(format, args...)
	}
}

func (e *Engine) loc() *time.Location {
	if e.cfg.Location != nil {
		if l := e.cfg.Location(); l != nil {
			return l
		}
	}
	return time.Local
}

func (e *Engine) moduleOK() bool {
	return e.cfg.ModuleAllowed != nil && e.cfg.ModuleAllowed()
}

func (e *Engine) stacking() bool {
	return e.cfg.Stacking != nil && e.cfg.Stacking()
}

func NormalizeCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func (d Discount) Advanced() bool {
	if d.Code != "" || d.TargetType != TargetAll || d.ValidFrom != "" || d.ValidUntil != "" {
		return true
	}
	for _, r := range d.Rules {
		if r.TriggerType != RuleIsStaff {
			return true
		}
	}
	return false
}

func (e *Engine) parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(TimeForm, s, e.loc())
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func (e *Engine) Usable(d Discount, now time.Time) bool {
	if !d.Active || d.Value <= 0 {
		return false
	}
	if d.MaxUses > 0 && d.UsedCount >= d.MaxUses {
		return false
	}
	if t, ok := e.parseTime(d.ValidFrom); ok && now.Before(t) {
		return false
	}
	if t, ok := e.parseTime(d.ValidUntil); ok && now.After(t) {
		return false
	}
	return true
}

const selectSQL = `SELECT id, label, kind, value, active, code, auto_apply, target_type, target_value,
	COALESCE(DATE_FORMAT(valid_from, '%Y-%m-%dT%H:%i'), ''), COALESCE(DATE_FORMAT(valid_until, '%Y-%m-%dT%H:%i'), ''),
	max_uses, used_count, require_full_payment FROM discount_presets`

func (e *Engine) load(where string, args ...interface{}) ([]Discount, error) {
	rows, err := e.cfg.DB.Query(selectSQL+where+" ORDER BY sort_order, id", args...)
	if err != nil {
		return nil, fmt.Errorf("load discounts: %w", err)
	}
	var out []Discount
	for rows.Next() {
		var d Discount
		var code sql.NullString
		if err := rows.Scan(&d.ID, &d.Label, &d.Kind, &d.Value, &d.Active, &code, &d.AutoApply, &d.TargetType, &d.TargetValue,
			&d.ValidFrom, &d.ValidUntil, &d.MaxUses, &d.UsedCount, &d.RequireFullPayment); err != nil {
			rows.Close()
			return nil, fmt.Errorf("load discounts: scan: %w", err)
		}
		d.Code = code.String
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("load discounts: rows: %w", err)
	}
	rows.Close()

	rr, err := e.cfg.DB.Query("SELECT id, discount_id, trigger_type, subject_type, subject_value, amount FROM discount_rules ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("load discount rules: %w", err)
	}
	defer rr.Close()
	byDiscount := map[int64][]Rule{}
	for rr.Next() {
		var r Rule
		if err := rr.Scan(&r.ID, &r.DiscountID, &r.TriggerType, &r.SubjectType, &r.SubjectValue, &r.Amount); err != nil {
			return nil, fmt.Errorf("load discount rules: scan: %w", err)
		}
		byDiscount[r.DiscountID] = append(byDiscount[r.DiscountID], r)
	}
	if err := rr.Err(); err != nil {
		return nil, fmt.Errorf("load discount rules: rows: %w", err)
	}
	for i := range out {
		out[i].Rules = byDiscount[out[i].ID]
	}
	return out, nil
}

func (e *Engine) LoadExtras() (map[int64]Extras, error) {
	all, err := e.load("")
	if err != nil {
		return nil, err
	}
	out := make(map[int64]Extras, len(all))
	for _, d := range all {
		out[d.ID] = d.Extras
	}
	return out, nil
}

func splitIDs(csv string) ([]int64, bool) {
	var out []int64
	for _, p := range strings.Split(csv, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n <= 0 {
			return nil, false
		}
		out = append(out, n)
	}
	return out, len(out) > 0
}

func (e *Engine) normalizeSubjects(kind, csv string) (string, bool) {
	csv = strings.TrimSpace(csv)
	if kind == TargetItem || (kind == TargetCategory && e.cfg.NumericCategories) {
		ids, ok := splitIDs(csv)
		if !ok {
			return "", false
		}
		parts := make([]string, len(ids))
		for i, n := range ids {
			parts[i] = strconv.FormatInt(n, 10)
		}
		return strings.Join(parts, ","), true
	}
	var parts []string
	for _, p := range strings.Split(csv, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ","), len(parts) > 0
}

func (e *Engine) validate(x *Extras) error {
	x.Code = NormalizeCode(x.Code)
	if x.Code != "" && !codeRegexp.MatchString(x.Code) {
		return ErrCodeFormat
	}
	x.TargetValue = strings.TrimSpace(x.TargetValue)
	switch x.TargetType {
	case TargetAll:
		x.TargetValue = ""
	case TargetCategory, TargetItem:
		v, ok := e.normalizeSubjects(x.TargetType, x.TargetValue)
		if !ok {
			return ErrTargetInvalid
		}
		x.TargetValue = v
	default:
		return ErrTargetInvalid
	}
	x.ValidFrom, x.ValidUntil = strings.TrimSpace(x.ValidFrom), strings.TrimSpace(x.ValidUntil)
	from, hasFrom := e.parseTime(x.ValidFrom)
	until, hasUntil := e.parseTime(x.ValidUntil)
	if (x.ValidFrom != "" && !hasFrom) || (x.ValidUntil != "" && !hasUntil) || (hasFrom && hasUntil && !until.After(from)) {
		return ErrDatesInvalid
	}
	if x.MaxUses < 0 {
		x.MaxUses = 0
	}
	if len(x.Rules) > MaxRules {
		return ErrRuleInvalid
	}
	for i := range x.Rules {
		r := &x.Rules[i]
		r.SubjectValue = strings.TrimSpace(r.SubjectValue)
		switch {
		case r.TriggerType == RuleIsStaff:
			r.Amount, r.SubjectType, r.SubjectValue = 0, "", ""
		case r.TriggerType == RuleMinItems || r.TriggerType == RuleMinValue:
			if r.Amount < 1 {
				return ErrRuleInvalid
			}
			r.SubjectType, r.SubjectValue = "", ""
		case r.TriggerType == RuleChannel:
			var keys []string
			for _, k := range strings.Split(r.SubjectValue, ",") {
				k = strings.ToLower(strings.TrimSpace(k))
				if k == "" {
					continue
				}
				if !channelRegexp.MatchString(k) {
					return ErrRuleInvalid
				}
				keys = append(keys, k)
			}
			if len(keys) == 0 {
				return ErrRuleInvalid
			}
			r.Amount, r.SubjectType, r.SubjectValue = 0, "", strings.Join(keys, ",")
		case r.TriggerType == RuleContains || e.cfg.ExtraTriggers[r.TriggerType]:
			if r.Amount < 1 {
				r.Amount = 1
			}
			if r.SubjectType == "" && r.TriggerType != RuleContains {
				r.SubjectValue = ""
				continue
			}
			if r.SubjectType != SubjectItem && r.SubjectType != SubjectCategory {
				return ErrRuleInvalid
			}
			v, ok := e.normalizeSubjects(r.SubjectType, r.SubjectValue)
			if !ok || strings.Contains(v, ",") {
				return ErrRuleInvalid
			}
			r.SubjectValue = v
		default:
			return ErrRuleInvalid
		}
	}
	return nil
}

func (e *Engine) CheckExtras(x Extras) error {
	if err := e.validate(&x); err != nil {
		return err
	}
	d := Discount{Extras: x}
	if d.Advanced() && !e.moduleOK() {
		return ErrModuleNotAllowed
	}
	return nil
}

func (e *Engine) SaveExtras(discountID int64, x Extras) error {
	if err := e.CheckExtras(x); err != nil {
		return err
	}
	if err := e.validate(&x); err != nil {
		return err
	}
	var code, from, until interface{}
	if x.Code != "" {
		code = x.Code
	}
	if x.ValidFrom != "" {
		from = strings.Replace(x.ValidFrom, "T", " ", 1) + ":00"
	}
	if x.ValidUntil != "" {
		until = strings.Replace(x.ValidUntil, "T", " ", 1) + ":00"
	}
	auto := 0
	if x.AutoApply {
		auto = 1
	}
	fullPay := 0
	if x.RequireFullPayment {
		fullPay = 1
	}
	tx, err := e.cfg.DB.BeginTx(context.Background(), nil)
	if err != nil {
		return fmt.Errorf("save discount %d: begin: %w", discountID, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE discount_presets SET code = ?, auto_apply = ?, target_type = ?, target_value = ?, valid_from = ?, valid_until = ?, max_uses = ?, require_full_payment = ? WHERE id = ?",
		code, auto, x.TargetType, x.TargetValue, from, until, x.MaxUses, fullPay, discountID); err != nil {
		if strings.Contains(err.Error(), "Error 1062") {
			return ErrCodeTaken
		}
		return fmt.Errorf("save discount %d: update: %w", discountID, err)
	}
	if _, err := tx.Exec("DELETE FROM discount_rules WHERE discount_id = ?", discountID); err != nil {
		return fmt.Errorf("save discount %d: clear rules: %w", discountID, err)
	}
	for _, r := range x.Rules {
		if _, err := tx.Exec("INSERT INTO discount_rules (discount_id, trigger_type, subject_type, subject_value, amount) VALUES (?, ?, ?, ?, ?)",
			discountID, r.TriggerType, r.SubjectType, r.SubjectValue, r.Amount); err != nil {
			return fmt.Errorf("save discount %d: insert rule: %w", discountID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save discount %d: commit: %w", discountID, err)
	}
	e.InvalidateCache()
	return nil
}

func (e *Engine) InvalidateCache() {
	e.mu.Lock()
	e.autoAt = time.Time{}
	e.mu.Unlock()
}

func (e *Engine) autos() ([]Discount, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if time.Since(e.autoAt) < 15*time.Second {
		return e.autoSet, nil
	}
	all, err := e.load(" WHERE active = 1 AND auto_apply = 1")
	if err != nil {
		return nil, err
	}
	e.autoSet, e.autoAt = all, time.Now()
	return all, nil
}

func (e *Engine) ruleMatches(r Rule, cart Cart) (bool, error) {
	switch r.TriggerType {
	case RuleIsStaff:
		return cart.IsStaff, nil
	case RuleMinItems:
		var n int64
		for _, l := range cart.Lines {
			n += int64(l.Qty)
		}
		return n >= r.Amount, nil
	case RuleMinValue:
		var t int64
		for _, l := range cart.Lines {
			t += l.TotalCents
		}
		return t >= r.Amount, nil
	case RuleChannel:
		for _, k := range strings.Split(r.SubjectValue, ",") {
			if strings.TrimSpace(k) == cart.Channel {
				return true, nil
			}
		}
		return false, nil
	case RuleContains:
		var n int64
		for _, l := range cart.Lines {
			if lineInSubject(l, r.SubjectType, r.SubjectValue) {
				n += int64(l.Qty)
			}
		}
		return n >= r.Amount, nil
	}
	if e.cfg.ExtraTriggers[r.TriggerType] && e.cfg.ExtraRule != nil {
		return e.cfg.ExtraRule(r, cart)
	}
	return false, ErrRuleInvalid
}

func lineInSubject(l Line, subjectType, value string) bool {
	switch subjectType {
	case SubjectItem:
		n, err := strconv.ParseInt(value, 10, 64)
		return err == nil && n == l.ItemID
	case SubjectCategory:
		for _, c := range l.Categories {
			if c == strings.ToLower(value) {
				return true
			}
		}
	}
	return false
}

func (e *Engine) rulesMatch(d Discount, cart Cart) (bool, error) {
	for _, r := range d.Rules {
		ok, err := e.ruleMatches(r, cart)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

type candidate struct {
	id       int64
	label    string
	kind     string
	value    float64
	items    map[int64]bool
	category map[string]bool
}

func (c candidate) eligible(l Line) bool {
	if c.items != nil {
		return c.items[l.ItemID]
	}
	if c.category != nil {
		for _, k := range l.Categories {
			if c.category[k] {
				return true
			}
		}
		return false
	}
	return true
}

func candidateOf(d Discount) candidate {
	c := candidate{id: d.ID, label: d.Label, kind: d.Kind, value: float64(d.Value)}
	switch d.TargetType {
	case TargetItem:
		ids, _ := splitIDs(d.TargetValue)
		c.items = map[int64]bool{}
		for _, id := range ids {
			c.items[id] = true
		}
	case TargetCategory:
		c.category = map[string]bool{}
		for _, k := range strings.Split(d.TargetValue, ",") {
			if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
				c.category[k] = true
			}
		}
	}
	return c
}

func saving(base int64, kind string, value float64) int64 {
	if base <= 0 || value <= 0 {
		return 0
	}
	switch kind {
	case KindAmount:
		if int64(value) > base {
			return base
		}
		return int64(value)
	case KindPercentage:
		if value > 100 {
			value = 100
		}
		return int64(math.Round(float64(base) * value / 100.0))
	}
	return 0
}

func (e *Engine) now(cart Cart) time.Time {
	if cart.Now.IsZero() {
		return time.Now().In(e.loc())
	}
	return cart.Now
}

func (e *Engine) Compute(spec Spec, cart Cart) (Outcome, error) {
	out := Outcome{PerLine: make([]int64, len(cart.Lines))}
	now := e.now(cart)
	moduleOK := e.moduleOK()
	var cands []candidate
	seen := map[int64]bool{}
	addCand := func(c candidate) {
		if c.id > 0 {
			if seen[c.id] {
				return
			}
			seen[c.id] = true
		}
		cands = append(cands, c)
	}

	switch spec.Mode {
	case ModeAmount:
		if spec.AmountCents > 0 {
			cands = append(cands, candidate{label: spec.Label, kind: KindAmount, value: float64(spec.AmountCents)})
		}
	case ModePercentage:
		if spec.Percent > 0 {
			cands = append(cands, candidate{label: spec.Label, kind: KindPercentage, value: spec.Percent})
		}
	}
	presetIDs := spec.PresetIDs
	if spec.PresetID > 0 {
		presetIDs = append([]int64{spec.PresetID}, presetIDs...)
	}
	if spec.Mode == ModePreset && len(presetIDs) == 0 {
		return out, ErrNotFound
	}
	for _, pid := range presetIDs {
		all, err := e.load(" WHERE id = ?", pid)
		if err != nil {
			return out, err
		}
		if len(all) == 0 {
			return out, ErrNotFound
		}
		if !e.Usable(all[0], now) {
			return out, ErrCouponInvalid
		}
		addCand(candidateOf(all[0]))
	}
	if spec.Mode == ModeCoupon || spec.CouponCode != "" {
		code := NormalizeCode(spec.CouponCode)
		if code == "" || !moduleOK {
			return out, ErrCouponInvalid
		}
		all, err := e.load(" WHERE code = ?", code)
		if err != nil {
			return out, err
		}
		if len(all) == 0 || !e.Usable(all[0], now) {
			return out, ErrCouponInvalid
		}
		ok, err := e.rulesMatch(all[0], cart)
		if err != nil {
			return out, err
		}
		c := candidateOf(all[0])
		if !ok || !anyEligible(c, cart) {
			return out, ErrCouponInvalid
		}
		addCand(c)
	}
	if spec.Auto && !cart.PricesFinal {
		all, err := e.autos()
		if err != nil {
			return out, err
		}
		for _, d := range all {
			if !e.Usable(d, now) || (d.Advanced() && !moduleOK) {
				continue
			}
			ok, err := e.rulesMatch(d, cart)
			if err != nil {
				return out, err
			}
			if ok {
				addCand(candidateOf(d))
			}
		}
	}
	if len(cands) == 0 {
		return out, nil
	}

	return e.allocate(cands, cart, out), nil
}

func (e *Engine) allocate(cands []candidate, cart Cart, out Outcome) Outcome {
	remaining := make([]int64, len(cart.Lines))
	for i, l := range cart.Lines {
		remaining[i] = l.TotalCents
	}
	baseOf := func(c candidate) (int64, []int) {
		var idx []int
		var base int64
		for i, l := range cart.Lines {
			if remaining[i] > 0 && c.eligible(l) {
				idx = append(idx, i)
				base += remaining[i]
			}
		}
		return base, idx
	}
	apply := func(c candidate, save int64, idx []int, base int64) {
		left := save
		for n, i := range idx {
			share := left
			if n < len(idx)-1 {
				share = int64(math.Round(float64(save) * float64(remaining[i]) / float64(base)))
				if share > left {
					share = left
				}
			}
			if share > remaining[i] {
				share = remaining[i]
			}
			remaining[i] -= share
			out.PerLine[i] += share
			left -= share
		}
		if got := save - left; got > 0 {
			out.Applied = append(out.Applied, Applied{ID: c.id, Label: c.label, Cents: got})
		}
	}

	if e.stacking() {
		for _, c := range cands {
			base, idx := baseOf(c)
			apply(c, saving(base, c.kind, c.value), idx, base)
		}
	} else {
		bestSave, bestAt := int64(0), -1
		for n, c := range cands {
			base, _ := baseOf(c)
			if s := saving(base, c.kind, c.value); s > bestSave {
				bestSave, bestAt = s, n
			}
		}
		if bestAt >= 0 {
			c := cands[bestAt]
			base, idx := baseOf(c)
			apply(c, bestSave, idx, base)
		}
	}
	for _, v := range out.PerLine {
		out.TotalCents += v
	}
	return out
}

func anyEligible(c candidate, cart Cart) bool {
	for _, l := range cart.Lines {
		if c.eligible(l) {
			return true
		}
	}
	return false
}

func (e *Engine) RecordUse(ex Execer, applied []Applied) error {
	for _, a := range applied {
		if a.ID <= 0 {
			continue
		}
		if _, err := ex.Exec("UPDATE discount_presets SET used_count = used_count + 1 WHERE id = ?", a.ID); err != nil {
			e.logf("discount use: increment failed discount_id=%d label=%q err=%v", a.ID, a.Label, err)
			return fmt.Errorf("record discount use %d: %w", a.ID, err)
		}
	}
	return nil
}

func (e *Engine) CheckCoupon(code string, cart *Cart) (CouponInfo, error) {
	code = NormalizeCode(code)
	if code == "" || !e.moduleOK() {
		return CouponInfo{}, ErrCouponInvalid
	}
	all, err := e.load(" WHERE code = ?", code)
	if err != nil {
		return CouponInfo{}, err
	}
	now := time.Now().In(e.loc())
	if cart != nil {
		now = e.now(*cart)
	}
	if len(all) == 0 || !e.Usable(all[0], now) {
		return CouponInfo{}, ErrCouponInvalid
	}
	d := all[0]
	if cart != nil {
		ok, err := e.rulesMatch(d, *cart)
		if err != nil {
			return CouponInfo{}, err
		}
		if !ok || !anyEligible(candidateOf(d), *cart) {
			return CouponInfo{}, ErrCouponInvalid
		}
	}
	return CouponInfo{ID: d.ID, Label: d.Label, Kind: d.Kind, Value: d.Value}, nil
}

func (e *Engine) PickableIDs() (map[int64]bool, error) {
	all, err := e.load("")
	if err != nil {
		return nil, err
	}
	now := time.Now().In(e.loc())
	out := make(map[int64]bool, len(all))
	for _, d := range all {
		if e.Usable(d, now) {
			out[d.ID] = true
		}
	}
	return out, nil
}

func (e *Engine) CouponsAvailable() (bool, error) {
	if !e.moduleOK() {
		return false, nil
	}
	var n int
	if err := e.cfg.DB.QueryRow("SELECT COUNT(*) FROM discount_presets WHERE active = 1 AND code IS NOT NULL").Scan(&n); err != nil {
		return false, fmt.Errorf("count coupons: %w", err)
	}
	return n > 0, nil
}

func (e *Engine) ListingPrice(line Line, channel string) int64 {
	price := line.TotalCents
	if price <= 0 {
		return price
	}
	all, err := e.autos()
	if err != nil {
		e.logf("discounts: listing price load failed item_id=%d channel=%s err=%v", line.ItemID, channel, err)
		return price
	}
	now := time.Now().In(e.loc())
	moduleOK := e.moduleOK()
	cart := Cart{Channel: channel, Now: now}
	stack := e.stacking()
	best, stacked := int64(0), price
	for _, d := range all {
		if !e.Usable(d, now) || (d.Advanced() && !moduleOK) {
			continue
		}
		onlyChannel := true
		for _, r := range d.Rules {
			if r.TriggerType != RuleChannel {
				onlyChannel = false
				break
			}
			if ok, _ := e.ruleMatches(r, cart); !ok {
				onlyChannel = false
				break
			}
		}
		if !onlyChannel {
			continue
		}
		c := candidateOf(d)
		if !c.eligible(line) {
			continue
		}
		if stack {
			stacked -= saving(stacked, c.kind, c.value)
		} else if v := saving(price, c.kind, c.value); v > best {
			best = v
		}
	}
	if stack {
		return stacked
	}
	return price - best
}
