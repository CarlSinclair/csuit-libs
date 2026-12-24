package currency

import (
	"sort"
	"strings"
	"sync"

	"golang.org/x/text/language"
)

type Profile struct {
	Symbol string
	Locale language.Tag
	Ending int64
}

var (
	profileMu sync.RWMutex
	profiles  = map[string]Profile{
		"USD": {Symbol: "US$ ", Locale: language.AmericanEnglish, Ending: 99},
		"EUR": {Symbol: "€ ", Locale: language.German, Ending: 99},
		"GBP": {Symbol: "£ ", Locale: language.BritishEnglish, Ending: 99},
		"CAD": {Symbol: "C$ ", Locale: language.MustParse("en-CA"), Ending: 99},
		"BRL": {Symbol: "R$ ", Locale: language.BrazilianPortuguese, Ending: 90},
		"ARS": {Symbol: "AR$ ", Locale: language.Spanish, Ending: 99},
	}
)

func RegisterProfile(code string, p Profile) {
	code = Normalize(code)
	if code == "" {
		return
	}
	if p.Ending <= 0 || p.Ending > 99 {
		p.Ending = 99
	}
	if p.Symbol == "" {
		p.Symbol = code + " "
	}
	if p.Locale == language.Und {
		p.Locale = language.AmericanEnglish
	}
	profileMu.Lock()
	profiles[code] = p
	profileMu.Unlock()
}

func profiled() []string {
	profileMu.RLock()
	out := make([]string, 0, len(profiles))
	for code := range profiles {
		out = append(out, code)
	}
	profileMu.RUnlock()
	sort.Strings(out)
	return out
}

func profileOf(code string) Profile {
	code = strings.ToUpper(strings.TrimSpace(code))
	profileMu.RLock()
	p, ok := profiles[code]
	profileMu.RUnlock()
	if ok {
		return p
	}
	return Profile{Symbol: code + " ", Locale: language.AmericanEnglish, Ending: 99}
}

func Symbol(code string) string {
	code = Normalize(code)
	if code == "" {
		code = Default()
	}
	return profileOf(code).Symbol
}
