package account

import (
	"fmt"
	"html"
	"html/template"
	"net/http"
	"slices"
	"strings"

	"github.com/CarlSinclair/csuit-libs/auditlog"
	"github.com/CarlSinclair/csuit-libs/csrfkit"
	"github.com/CarlSinclair/csuit-libs/i18nkit"
	"github.com/CarlSinclair/csuit-libs/logger"
)

// MaxNameLen is the longest account name the profile card takes.
const MaxNameLen = 120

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
	fmt.Fprintf(&b, `<div class="form-group"><label for="pf-name">%s</label><input id="pf-name" name="name" type="text" maxlength="%d" value="%s"></div>`, e(c.T(c.Lang, "acct.profile_name")), MaxNameLen, e(c.Name))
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

// ProfileCard renders the name and language form for an account of the users table.
func (k *Kit) ProfileCard(lang, csrf, name string, langs []string) template.HTML {
	choices := make([]LangChoice, 0, len(langs))
	for _, c := range langs {
		choices = append(choices, LangChoice{Code: c, Name: i18nkit.LanguageName(c)})
	}
	return ProfileCardHTML(ProfileCard{Lang: lang, T: func(l, key string) string { return k.t(l, key) }, CSRFField: csrfkit.FieldName, CSRF: csrf, Name: name, Current: lang, Choices: choices})
}

// SaveProfile handles that form. saved, when set, runs after the row is written.
func (k *Kit) SaveProfile(langs func() []string, saved func(r *http.Request, id int64)) http.HandlerFunc {
	return k.guard(func(w http.ResponseWriter, r *http.Request, cur *Current, a row) {
		name, lang := strings.TrimSpace(r.FormValue("name")), r.FormValue("lang")
		if n := len([]rune(name)); n > MaxNameLen || !slices.Contains(langs(), lang) {
			logger.Warn("%s auth: profile refused account=%d lang=%q name length=%d", k.cfg.Name, a.ID, lang, n)
			k.back(w, r, "error", "profile_failed")
			return
		}
		auditlog.Observe(r, "profile", auditlog.RowSnap(k.db, `SELECT name, lang AS language FROM users WHERE id=?`, a.ID))
		if _, err := k.db.ExecContext(r.Context(), `UPDATE users SET name=?, lang=? WHERE id=?`, name, lang, a.ID); err != nil {
			logger.Error("%s auth: save profile of account %d: %v", k.cfg.Name, a.ID, err)
			k.back(w, r, "error", "profile_failed")
			return
		}
		if saved != nil {
			saved(r, a.ID)
		}
		k.back(w, r, "success", "profile_saved")
	})
}
