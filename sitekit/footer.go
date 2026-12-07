package sitekit

import (
	"html"
	"html/template"
	"net/url"
	"strings"

)

type phrases struct {
	family string
	made   string
	by     string
}

var table = map[string]phrases{
	"en": {"Part of the {suite} family", "Made with", "by"},
	"pt": {"Parte da família {suite}", "Feito com", "por"},
	"es": {"Parte de la familia {suite}", "Hecho con", "por"},
	"fr": {"Fait partie de la famille {suite}", "Fait avec", "par"},
	"it": {"Parte della famiglia {suite}", "Fatto con", "da"},
	"ja": {"{suite} ファミリーの一員", "愛を込めて", "制作:"},
	"ko": {"{suite} 패밀리의 일원", "사랑을 담아", "제작:"},
	"ru": {"Часть семейства {suite}", "Сделано с", "от"},
	"zh": {"{suite} 大家庭的一员", "用爱制作", "作者"},
	"ar": {"جزء من عائلة {suite}", "صُنع بـ", "بواسطة"},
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

func SuiteLine(lang, app, name, siteURL string) template.HTML {
	if name == "" || siteURL == "" {
		return ""
	}
	q := url.Values{"utm_source": {app}, "utm_medium": {"referral"}}
	link := `<a href="` + html.EscapeString(siteURL+"?"+q.Encode()) + `" rel="noopener">` + html.EscapeString(name) + `</a>`
	return template.HTML(strings.Replace(html.EscapeString(lookup(lang).family), "{suite}", link, 1))
}

func MadeWith(lang string) string { return lookup(lang).made }

func MadeBy(lang string) string { return lookup(lang).by }

func FuncMap(name, siteURL string) template.FuncMap {
	return template.FuncMap{
		"suiteFamily": func(lang, app string) template.HTML { return SuiteLine(lang, app, name, siteURL) },
		"madeWith":    MadeWith,
		"madeBy":      MadeBy,
	}
}
