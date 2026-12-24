// Package intlkit is the international module shared by the apps: whether a
// tenant has it, the per-item modal for names and prices in other languages and
// currencies, and the name and price a visitor sees.
package intlkit

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CarlSinclair/csuit-libs/currency"
	"github.com/CarlSinclair/csuit-libs/logger"
)

const Module = currency.ModuleInternational

const (
	maxNameRunes = 200
)

// ErrInvalid marks input the user can correct.
var ErrInvalid = errors.New("intlkit: invalid entry")

// Approved reports whether the plan includes the module, from the tenant's
// approve_<module> setting.
func Approved(get func(key string) string) bool {
	switch strings.ToLower(strings.TrimSpace(get("approve_" + Module))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// Names decodes a stored language to name map.
func Names(stored string) (map[string]string, error) {
	out := map[string]string{}
	if strings.TrimSpace(stored) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(stored), &out); err != nil {
		return map[string]string{}, fmt.Errorf("intlkit: stored names: %w", err)
	}
	return out, nil
}

// Name is the name shown to a visitor in lang: the stored translation while the
// module is on, otherwise fallback.
func Name(enabled bool, stored, lang, fallback string) string {
	if !enabled || stored == "" {
		return fallback
	}
	names, err := Names(stored)
	if err != nil {
		logger.Error("intlkit: stored names unreadable, showing the original: %v", err)
		return fallback
	}
	lang = strings.ToLower(strings.TrimSpace(lang))
	if v := names[lang]; v != "" {
		return v
	}
	short, _, _ := strings.Cut(lang, "-")
	if v := names[short]; v != "" {
		return v
	}
	return fallback
}

// Override is the explicit price in cur, if the module is on and one is stored.
func Override(enabled bool, stored, cur string) (int64, bool) {
	if !enabled || stored == "" {
		return 0, false
	}
	o, err := currency.ParseOverrides(stored)
	if err != nil {
		logger.Error("intlkit: stored price overrides unreadable, converting instead: %v", err)
		return 0, false
	}
	v, ok := o[currency.Normalize(cur)]
	return v, ok
}

// Change is one add or remove from the modal. Choice is a language or a currency
// code; the two are independent. Field is set only for dialogs that declare
// more than a name and a price.
type Change struct {
	Field  string
	Choice string
	Value  string
	Remove bool
}

// Resolve tells whether choice is one of languages (returned as the stored key)
// or a currency other than baseCur.
func Resolve(choice, baseCur string, languages []string) (lang, cur string, err error) {
	choice = strings.TrimSpace(choice)
	if i := slices.IndexFunc(languages, func(l string) bool { return strings.EqualFold(l, choice) }); i >= 0 {
		return strings.ToLower(languages[i]), "", nil
	}
	code := strings.ToUpper(choice)
	if !slices.Contains(currency.Supported(), code) || code == currency.Normalize(baseCur) {
		return "", "", fmt.Errorf("%w: unknown language or currency %q", ErrInvalid, choice)
	}
	return "", code, nil
}

// SetText returns the stored language to text map with lang set to value, or
// without lang when remove is true.
func SetText(stored, lang, value string, remove bool, maxRunes int) (string, error) {
	m, err := Names(stored)
	if err != nil {
		return "", err
	}
	if remove {
		delete(m, lang)
	} else {
		value = strings.TrimSpace(value)
		if value == "" || utf8.RuneCountInString(value) > maxRunes {
			return "", fmt.Errorf("%w: empty or too long text", ErrInvalid)
		}
		m[lang] = value
	}
	out, err := encodeText(m)
	if err != nil {
		return "", err
	}
	if !remove && len(out) > maxRunes*20 {
		return "", fmt.Errorf("%w: too many translations", ErrInvalid)
	}
	return out, nil
}

// DropCopy removes the lang entry when it only repeats the previous original, so
// that an edit of the original is not hidden behind the old copy.
func DropCopy(stored, lang, previous string) (string, error) {
	m, err := Names(stored)
	if err != nil {
		return stored, err
	}
	lang = strings.ToLower(strings.TrimSpace(lang))
	if v, ok := m[lang]; !ok || strings.TrimSpace(v) != strings.TrimSpace(previous) {
		return stored, nil
	}
	delete(m, lang)
	return encodeText(m)
}

func encodeText(m map[string]string) (string, error) {
	if len(m) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("intlkit: encode text: %w", err)
	}
	return string(raw), nil
}

// ParseAmount reads a positive money amount, with either decimal mark, as cents.
func ParseAmount(value string) (int64, error) {
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(value), ",", "."), 64)
	if err != nil || !(f > 0) || f > 1e9 || math.Round(f*100) < 1 {
		return 0, fmt.Errorf("%w: bad amount %q", ErrInvalid, value)
	}
	return int64(math.Round(f * 100)), nil
}

// Amount formats cents the way ParseAmount reads them.
func Amount(cents int64) string { return strconv.FormatFloat(float64(cents)/100, 'f', 2, 64) }

// Apply returns the stored names and prices with the change made. languages are
// the codes the app can show.
func Apply(names, prices, baseCur string, languages []string, c Change) (string, string, error) {
	if !c.Remove && strings.TrimSpace(c.Value) == "" {
		return "", "", fmt.Errorf("%w: empty value", ErrInvalid)
	}
	lang, code, err := Resolve(c.Choice, baseCur, languages)
	if err != nil {
		return "", "", err
	}
	if lang != "" {
		out, err := SetText(names, lang, c.Value, c.Remove, maxNameRunes)
		if err != nil {
			return "", "", err
		}
		return out, prices, nil
	}
	o, err := currency.ParseOverrides(prices)
	if err != nil {
		return "", "", fmt.Errorf("intlkit: stored price overrides: %w", err)
	}
	if o == nil {
		o = currency.Overrides{}
	}
	if c.Remove {
		delete(o, code)
	} else {
		v, err := ParseAmount(c.Value)
		if err != nil {
			return "", "", err
		}
		o[code] = v
	}
	clean, err := currency.CleanOverrides(o, baseCur)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	out := ""
	if len(clean) > 0 {
		if out, err = clean.Encode(); err != nil {
			return "", "", fmt.Errorf("intlkit: encode price overrides: %w", err)
		}
	}
	return names, out, nil
}

//go:embed locales/*.json
var localeFS embed.FS

func text(lang string) map[string]string {
	short, _, _ := strings.Cut(strings.ToLower(lang), "-")
	raw, err := localeFS.ReadFile("locales/" + short + ".json")
	if err != nil {
		raw, err = localeFS.ReadFile("locales/en.json")
	}
	out := map[string]string{}
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		logger.Error("intlkit: load locale %q: %v", lang, err)
	}
	return out
}
