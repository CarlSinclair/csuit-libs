package emailkit

import (
	"html/template"
	"net/url"
	"strings"
)

func TextBody(th Theme, text string) template.HTML {
	var b strings.Builder
	for _, para := range strings.Split(strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n"), "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if u, err := url.Parse(para); err == nil && u.Scheme == "https" && u.Host != "" && !strings.ContainsAny(para, " \n") {
			b.WriteString(`<p style="margin:20px 0;"><a href="` + esc(para) + `" style="display:inline-block;padding:12px 22px;background:` + th.Primary + `;color:` + th.ButtonText + `;text-decoration:none;border-radius:8px;font-weight:600;">` + esc(para) + `</a></p>`)
			continue
		}
		b.WriteString(`<p style="margin:0 0 14px;">` + strings.ReplaceAll(esc(para), "\n", "<br>") + `</p>`)
	}
	return template.HTML(b.String())
}

func FromText(th Theme, p Page, text string) string {
	return string(Wrap(th, p, TextBody(th, text)))
}
