package sitekit

import (
	"html"
	"html/template"
	"net/url"
	"strconv"
	"strings"
	"time"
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

const heart = `<svg class="cslove-h" viewBox="0 0 24 24" width="1em" height="1em" role="img" aria-label="love" focusable="false" fill="#03c03c"><path d="M12 21.35l-1.45-1.32C5.4 15.36 2 12.28 2 8.5 2 5.42 4.42 3 7.5 3c1.74 0 3.41.81 4.5 2.09C13.09 3.81 14.76 3 16.5 3 19.58 3 22 5.42 22 8.5c0 3.78-3.4 6.86-8.55 11.54L12 21.35z"/></svg>`

func Credits(lang, app, suiteName, siteURL string) template.HTML {
	p := lookup(lang)
	q := url.Values{"utm_source": {app}, "utm_medium": {"referral"}}
	var b strings.Builder
	if line := SuiteLine(lang, app, suiteName, siteURL); line != "" {
		b.WriteString(`<p class="footer-suite">` + string(line) + `</p>`)
	}
	b.WriteString(`<p class="cslove"><span class="cslove-t">` + html.EscapeString(p.made) + `</span>` + heart + `<span class="cslove-t">` + html.EscapeString(p.by) + `</span><a class="cslove-a" translate="no" href="https://carl-sinclair.com/?` + html.EscapeString(q.Encode()) + `" rel="author noopener" target="_blank">Carl Sinclair</a></p>`)
	return template.HTML(b.String())
}

func Signature(lang, app, appName, suiteName, siteURL string) template.HTML {
	return template.HTML(`<p class="footer-copy">&copy; ` + strconv.Itoa(time.Now().Year()) + ` ` + html.EscapeString(appName) + `</p>` + string(Credits(lang, app, suiteName, siteURL)))
}

func MadeWith(lang string) string { return lookup(lang).made }

func MadeBy(lang string) string { return lookup(lang).by }

func FuncMap(name, siteURL string) template.FuncMap {
	return template.FuncMap{
		"suiteFamily":   func(lang, app string) template.HTML { return SuiteLine(lang, app, name, siteURL) },
		"siteCredits":   func(lang, app string) template.HTML { return Credits(lang, app, name, siteURL) },
		"siteSignature": func(lang, app, appName string) template.HTML { return Signature(lang, app, appName, name, siteURL) },
		"madeWith":      MadeWith,
		"madeBy":        MadeBy,
	}
}
