package sitekit

import (
	"html"
	"html/template"
	"net/url"
	"strings"
)

const SuiteURL = "https://csuit.top/"

type phrases struct {
	family string
	made   string
	by     string
}

var table = map[string]phrases{
	"en": {"Part of the {csuit} family", "Made with", "by"},
	"pt": {"Parte da família {csuit}", "Feito com", "por"},
	"es": {"Parte de la familia {csuit}", "Hecho con", "por"},
	"fr": {"Fait partie de la famille {csuit}", "Fait avec", "par"},
	"it": {"Parte della famiglia {csuit}", "Fatto con", "da"},
	"ja": {"{csuit} ファミリーの一員", "愛を込めて", "制作:"},
	"ko": {"{csuit} 패밀리의 일원", "사랑을 담아", "제작:"},
	"ru": {"Часть семейства {csuit}", "Сделано с", "от"},
	"zh": {"{csuit} 大家庭的一员", "用爱制作", "作者"},
	"ar": {"جزء من عائلة {csuit}", "صُنع بـ", "بواسطة"},
}

func Languages() []string {
	return []string{"en", "pt", "es", "fr", "it", "ja", "ko", "ru", "zh", "ar"}
}

func lookup(lang string) phrases {
	l := strings.ToLower(strings.TrimSpace(lang))
	if p, ok := table[l]; ok {
		return p
	}
	if i := strings.IndexAny(l, "-_"); i > 0 {
		if p, ok := table[l[:i]]; ok {
			return p
		}
	}
	return table["en"]
}

func SuiteLine(lang, app string) template.HTML {
	q := url.Values{"utm_source": {app}, "utm_medium": {"referral"}}
	link := `<a href="` + html.EscapeString(SuiteURL+"?"+q.Encode()) + `" rel="noopener">CSuit</a>`
	return template.HTML(strings.Replace(html.EscapeString(lookup(lang).family), "{csuit}", link, 1))
}

func MadeWith(lang string) string { return lookup(lang).made }

func MadeBy(lang string) string { return lookup(lang).by }

func FuncMap() template.FuncMap {
	return template.FuncMap{
		"csuitFamily": SuiteLine,
		"madeWith":    MadeWith,
		"madeBy":      MadeBy,
	}
}
