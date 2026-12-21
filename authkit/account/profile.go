package account

import (
	"fmt"
	"html"
	"html/template"
	"strings"
)

type LangChoice struct {
	Code string
	Name string
}

type ProfileCard struct {
	Lang      string
	T         func(lang, key string) string
	CSRFField string
	CSRF      string
	Action    string
	Name      string
	Current   string
	Choices   []LangChoice
	SaveLabel string
}

func ProfileCardHTML(c ProfileCard) template.HTML {
	var b strings.Builder
	e := html.EscapeString
	action := c.Action
	if action == "" {
		action = "/account/profile"
	}
	fmt.Fprintf(&b, `<article class="card"><h2>%s</h2><form method="post" action="%s" class="stack"><input type="hidden" name="%s" value="%s">`, e(c.T(c.Lang, "acct.profile_title")), e(action), e(c.CSRFField), e(c.CSRF))
	b.WriteString(`<div class="crud-row-inline">`)
	fmt.Fprintf(&b, `<div class="form-group"><label for="pf-name">%s</label><input id="pf-name" name="name" type="text" maxlength="120" value="%s"></div>`, e(c.T(c.Lang, "acct.profile_name")), e(c.Name))
	fmt.Fprintf(&b, `<div class="form-group"><label for="pf-lang">%s</label><select id="pf-lang" name="lang">`, e(c.T(c.Lang, "acct.profile_language")))
	for _, ch := range c.Choices {
		sel := ""
		if ch.Code == c.Current {
			sel = " selected"
		}
		fmt.Fprintf(&b, `<option value="%s"%s>%s</option>`, e(ch.Code), sel, e(ch.Name))
	}
	b.WriteString(`</select></div></div>`)
	save := c.SaveLabel
	if save == "" {
		save = c.T(c.Lang, "acct.save")
	}
	fmt.Fprintf(&b, `<button type="submit" class="btn btn-primary">%s</button></form></article>`, e(save))
	return template.HTML(b.String())
}
