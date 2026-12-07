package currency

import (
	"encoding/json"
	"fmt"
	"sort"
)

const ModuleInternational = "international"

type Overrides map[string]int64

func ParseOverrides(raw string) (Overrides, error) {
	if raw == "" {
		return nil, nil
	}
	var in map[string]int64
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return nil, fmt.Errorf("parse price overrides: %w", err)
	}
	out := Overrides{}
	for cur, cents := range in {
		if n := Normalize(cur); n != "" && cents > 0 {
			out[n] = cents
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func CleanOverrides(in map[string]int64, base string) (Overrides, error) {
	base = Normalize(base)
	if base == "" {
		base = Default()
	}
	out := Overrides{}
	for cur, cents := range in {
		n := Normalize(cur)
		if n == "" {
			return nil, fmt.Errorf("unsupported currency %q", cur)
		}
		if cents < 0 {
			return nil, fmt.Errorf("negative price for %s", n)
		}
		if cents == 0 || n == base {
			continue
		}
		out[n] = cents
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (o Overrides) Encode() (string, error) {
	if len(o) == 0 {
		return "", nil
	}
	b, err := json.Marshal(map[string]int64(o))
	if err != nil {
		return "", fmt.Errorf("encode price overrides: %w", err)
	}
	return string(b), nil
}

func (o Overrides) Currencies() []string {
	out := make([]string, 0, len(o))
	for cur := range o {
		out = append(out, cur)
	}
	sort.Strings(out)
	return out
}

type Quote struct {
	Cents    int64
	Currency string
	Override bool
}

func Price(baseCents int64, baseCur, target string, o Overrides) (Quote, bool) {
	baseCur = Normalize(baseCur)
	if baseCur == "" {
		baseCur = Default()
	}
	target = Normalize(target)
	if target == "" || target == baseCur {
		return Quote{Cents: baseCents, Currency: baseCur}, true
	}
	if cents, ok := o[target]; ok && cents > 0 {
		return Quote{Cents: cents, Currency: target, Override: true}, true
	}
	if out, _, ok := Convert(baseCents, baseCur, target); ok {
		return Quote{Cents: CleanStep(out, target), Currency: target}, true
	}
	return Quote{Cents: baseCents, Currency: baseCur}, false
}
