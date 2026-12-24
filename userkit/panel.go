package userkit

import (
	"bytes"
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// PasswordSetter is implemented by stores whose admins may set a password
// directly; the edit form shows the field only then.
type PasswordSetter interface {
	SetPassword(ctx context.Context, id int64, password string) error
}

// RowAction is a product specific confirmed action on one user, offered inside
// the edit dialog. The panel posts
// id to Base+"/"+Key and the product handles it. "{email}" in Confirm is replaced
// by the user's email.
type RowAction struct {
	Key     string
	Label   string
	Icon    string
	Confirm string
	Show    func(User) bool
}

type PanelOptions struct {
	Base    string
	ListURL string
	T       func(key string) string
	Icon    func(name string) string
	CSRF    string
	Extra   []RowAction
	// PageLabel names one of Config.Pages; required when Pages is set.
	PageLabel func(key string) string
	// LimitURL, when set, replaces the add button target because the plan cap
	// on users is reached.
	LimitURL string
	// Usage is the plan cap counter shown beside the add button.
	Usage template.HTML
	// Fields adds product specific inputs to the edit dialog of a user, or to
	// the add dialog when u is nil. Config.SaveExtra receives what they post.
	Fields func(u *User) template.HTML
}

type PanelData struct {
	Users   []User
	Total   int
	Page    int
	PerPage int
	Query   string
	Self    int64
}

type panelRow struct {
	User
	Self    bool
	Actions []RowAction
	Fields  template.HTML
	Boxes   []panelPage
}

type panelPage struct {
	Key, Label string
	On         bool
}

type hidden struct{ Name, Value string }

// Panel renders the user list with its search, pager and modals, for embedding in
// a product's own layout. Forms post to Base+"/add", "/edit", "/reset" and
// "/delete", which Submit handles.
func (s *Service) Panel(d PanelData, o PanelOptions) template.HTML {
	icon := o.Icon
	if icon == nil {
		icon = func(name string) string { return "/static/ui/ui-icons.svg#fa-" + name }
	}
	list, err := url.Parse(o.ListURL)
	if err != nil {
		logger.Error("%s: users panel list url %q is invalid: %v", s.cfg.Product, o.ListURL, err)
		return ""
	}
	params := []hidden{}
	for k, v := range list.Query() {
		params = append(params, hidden{k, v[0]})
	}
	pageURL := func(n int) string {
		q := list.Query()
		if d.Query != "" {
			q.Set("q", d.Query)
		}
		q.Set("page", strconv.Itoa(n))
		u := *list
		u.RawQuery = q.Encode()
		return u.String()
	}
	pages := 1
	if d.PerPage > 0 && d.Total > d.PerPage {
		pages = (d.Total + d.PerPage - 1) / d.PerPage
	}
	prev, next := "", ""
	if d.Page > 1 {
		prev = pageURL(d.Page - 1)
	}
	if d.Page < pages {
		next = pageURL(d.Page + 1)
	}
	boxes := func(on []string) []panelPage {
		set := map[string]bool{}
		for _, k := range on {
			set[k] = true
		}
		out := make([]panelPage, 0, len(s.cfg.Pages))
		for _, p := range s.cfg.Pages {
			label := p.Key
			if o.PageLabel != nil {
				label = o.PageLabel(p.Key)
			}
			out = append(out, panelPage{p.Key, label, set[p.Key]})
		}
		return out
	}
	var addFields template.HTML
	if o.Fields != nil {
		addFields = o.Fields(nil)
	}
	rows := make([]panelRow, 0, len(d.Users))
	for _, u := range d.Users {
		row := panelRow{User: u, Self: u.ID == d.Self, Boxes: boxes(u.Pages)}
		if o.Fields != nil {
			user := u
			row.Fields = o.Fields(&user)
		}
		for _, a := range o.Extra {
			if !row.Self && (a.Show == nil || a.Show(u)) {
				row.Actions = append(row.Actions, a)
			}
		}
		rows = append(rows, row)
	}
	_, canSetPassword := s.cfg.Store.(PasswordSetter)
	tpl, err := template.New("users").Funcs(template.FuncMap{
		"t":     o.T,
		"fill":  func(text, email string) string { return strings.ReplaceAll(text, "{email}", email) },
		"icon":  icon,
		"paged": func(role string) bool { return s.pageRole(role) },
		"role":  func(name string) string { return o.T("userkit_role_" + name) },
		"pageOf": func() string {
			return strings.NewReplacer("{page}", strconv.Itoa(d.Page), "{pages}", strconv.Itoa(pages), "{total}", strconv.Itoa(d.Total)).Replace(o.T("userkit_page_of"))
		},
	}).Parse(panelHTML)
	if err != nil {
		logger.Error("%s: users panel template is invalid: %v", s.cfg.Product, err)
		return ""
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, map[string]any{
		"Rows": rows, "Roles": s.cfg.Roles, "DefaultRole": s.cfg.DefaultRole, "HasName": s.cfg.HasName,
		"CanDisable": s.cfg.CanDisable, "Password": !s.cfg.Passwordless, "SetPassword": canSetPassword && (!s.cfg.Passwordless || s.cfg.EditPassword),
		"Reset": !s.cfg.NoReset, "Base": o.Base, "Action": list.Path, "Params": params, "Query": d.Query,
		"LimitURL": o.LimitURL, "Usage": o.Usage, "CSRF": o.CSRF, "AddFields": addFields, "AddBoxes": boxes(s.cfg.DefaultPages), "Paged": pages > 1, "Prev": prev, "Next": next,
	}); err != nil {
		logger.Error("%s: users panel render failed: %v", s.cfg.Product, err)
		return ""
	}
	return template.HTML(buf.String())
}

// Submit handles one of the panel's posted forms. Failures are logged here and
// returned as *Error; the product shows "userkit_err_"+Code.
func (m Mount) Submit(r *http.Request, op string) (Credential, error) {
	var none Credential
	a, ok := m.Actor(r)
	if !ok {
		return none, m.refused(op, fail("forbidden", http.StatusForbidden))
	}
	if err := r.ParseForm(); err != nil {
		return none, m.refused(op, &Error{Code: "bad_request", Status: http.StatusBadRequest, Err: err})
	}
	f := r.PostForm
	if op == "add" {
		n := NewUser{Name: f.Get("name"), Email: f.Get("email"), Role: f.Get("role"), Password: f.Get("password")}
		if len(m.Svc.cfg.Pages) > 0 {
			n.Pages = []string{}
			if m.Svc.pageRole(n.Role) {
				n.Pages = append(n.Pages, f["pages"]...)
			}
		}
		u, cred, err := m.create(r, a, n)
		if err != nil {
			return cred, err
		}
		return cred, m.saveExtra(r, u.ID)
	}
	id, err := strconv.ParseInt(f.Get("id"), 10, 64)
	if err != nil || id <= 0 {
		return none, m.refused(op, fail("not_found", http.StatusNotFound))
	}
	switch op {
	case "edit":
		var p Patch
		if f.Has("name") {
			v := f.Get("name")
			p.Name = &v
		}
		if f.Has("role") {
			v := f.Get("role")
			p.Role = &v
		}
		if len(m.Svc.cfg.Pages) > 0 && f.Has("role") && m.Svc.pageRole(f.Get("role")) {
			v := append([]string{}, f["pages"]...)
			p.Pages = &v
		}
		if m.Svc.cfg.CanDisable && id != a.ID {
			v := f.Get("active") == ""
			p.Disabled = &v
		}
		pw := f.Get("password")
		setter, can := m.Svc.cfg.Store.(PasswordSetter)
		if pw != "" && can {
			if e := m.Svc.checkPassword(pw); e != nil {
				return none, m.refused(op, e)
			}
		}
		if _, err := m.update(r, a, id, p); err != nil {
			return none, err
		}
		if pw != "" && can {
			if err := setter.SetPassword(r.Context(), id, pw); err != nil {
				return none, m.refused("set password of user "+strconv.FormatInt(id, 10), &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err})
			}
			if m.Svc.cfg.AfterChange != nil && id != a.ID {
				if err := m.Svc.cfg.AfterChange(r.Context(), id); err != nil {
					return none, m.refused(op, &Error{Code: "session_revoke_failed", Status: http.StatusInternalServerError, Err: err})
				}
			}
		}
		return none, m.saveExtra(r, id)
	case "reset":
		return m.reset(r, a, id, "")
	case "delete":
		return none, m.remove(r, a, id)
	}
	return none, m.refused(op, fail("bad_request", http.StatusBadRequest))
}

func (m Mount) saveExtra(r *http.Request, id int64) error {
	if m.Svc.cfg.SaveExtra == nil {
		return nil
	}
	if err := m.Svc.cfg.SaveExtra(r.Context(), r, id); err != nil {
		return m.refused("save product fields of user "+strconv.FormatInt(id, 10), err)
	}
	return nil
}

const panelHTML = `<section class="card userkit">
<div class="userkit-tools"><form method="get" action="{{.Action}}" class="userkit-search">{{range .Params}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="search" name="q" value="{{.Query}}" placeholder="{{t "userkit_search"}}" aria-label="{{t "userkit_search"}}"><button type="submit" class="btn btn-secondary btn-icon-only" title="{{t "userkit_search"}}" aria-label="{{t "userkit_search"}}"><svg class="icon"><use href="{{icon "search"}}"></use></svg></button></form>
{{.Usage}}<a href="{{if .LimitURL}}{{.LimitURL}}{{else}}#userkit-add{{end}}" class="btn btn-primary btn-icon-only" title="{{t "userkit_add"}}" aria-label="{{t "userkit_add"}}"><svg class="icon"><use href="{{icon "plus"}}"></use></svg></a></div>
<div class="userkit-table"><table><thead><tr><th>{{t "userkit_id"}}</th><th>{{if .HasName}}{{t "userkit_name"}}{{else}}{{t "userkit_email"}}{{end}}</th><th>{{t "userkit_role"}}</th></tr></thead><tbody>
{{range .Rows}}<tr><td>{{.ID}}</td><td><a class="userkit-name" href="#userkit-edit-{{.ID}}">{{if .Name}}{{.Name}}{{else}}{{.Email}}{{end}}</a></td>
<td><div class="userkit-role"><span><span class="badge">{{role .Role}}</span>{{if .Disabled}} <span class="badge badge-danger">{{t "userkit_disabled"}}</span>{{end}}</span>{{if not .Self}}<a href="#userkit-delete-{{.ID}}" class="btn btn-sm btn-danger btn-icon-only" title="{{t "userkit_delete"}}" aria-label="{{t "userkit_delete"}}"><svg class="icon"><use href="{{icon "trash"}}"></use></svg></a>{{end}}</div></td></tr>
{{else}}<tr><td colspan="3" class="text-center opacity-70">{{t "no_results"}}</td></tr>{{end}}</tbody></table></div>
{{if .Paged}}<div class="userkit-pager">{{if .Prev}}<a class="btn btn-sm btn-secondary btn-icon-only" href="{{.Prev}}" title="{{t "userkit_prev"}}" aria-label="{{t "userkit_prev"}}"><svg class="icon"><use href="{{icon "chevron-left"}}"></use></svg></a>{{end}}<span>{{pageOf}}</span>{{if .Next}}<a class="btn btn-sm btn-secondary btn-icon-only" href="{{.Next}}" title="{{t "userkit_next"}}" aria-label="{{t "userkit_next"}}"><svg class="icon"><use href="{{icon "chevron-right"}}"></use></svg></a>{{end}}</div>{{end}}
</section>
{{define "head"}}<a href="#" class="modal-close-overlay" aria-label="{{t "userkit_close"}}"></a>{{end}}
{{define "title"}}<div class="modal-header"><h2>{{.}}</h2><a href="#" class="btn btn-sm btn-secondary btn-icon-only" title="{{t "userkit_close"}}" aria-label="{{t "userkit_close"}}"><svg class="icon"><use href="{{icon "x"}}"></use></svg></a></div>{{end}}
{{define "foot"}}<div class="modal-footer"><a href="#" class="btn btn-secondary btn-icon-only" title="{{t "userkit_cancel"}}" aria-label="{{t "userkit_cancel"}}"><svg class="icon"><use href="{{icon "x"}}"></use></svg></a><button type="submit" class="btn btn-primary btn-icon-only" title="{{t .}}" aria-label="{{t .}}"><svg class="icon"><use href="{{icon "check"}}"></use></svg></button></div>{{end}}
{{range $u := .Rows}}
<div id="userkit-edit-{{.ID}}" class="modal">{{template "head"}}<div class="modal-content card">{{template "title" (t "userkit_edit")}}<p class="userkit-note">{{.Email}}</p>
<form method="post" action="{{$.Base}}/edit" class="userkit-form"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}">
{{if $.HasName}}<label>{{t "userkit_name"}}<input name="name" type="text" value="{{.Name}}"></label>{{end}}
{{if not .Self}}<label>{{t "userkit_role"}}<select name="role">{{range $.Roles}}<option value="{{.Name}}"{{if paged .Name}} data-pages{{end}}{{if eq .Name $u.Role}} selected{{end}}>{{role .Name}}</option>{{end}}</select></label>{{end}}
{{if .Boxes}}<div class="userkit-pages"><span>{{t "userkit_pages"}}</span>{{range .Boxes}}<div class="userkit-switch"><label for="userkit-page-{{$u.ID}}-{{.Key}}">{{.Label}}</label><div class="tswitch"><input type="checkbox" class="tswitch-input" id="userkit-page-{{$u.ID}}-{{.Key}}" name="pages" value="{{.Key}}"{{if .On}} checked{{end}}><label for="userkit-page-{{$u.ID}}-{{.Key}}" class="tswitch-label"><div class="ball"></div></label></div></div>{{end}}</div>{{end}}
{{.Fields}}
{{if $.SetPassword}}<label>{{t "userkit_password"}}<input name="password" type="password" autocomplete="new-password"></label>{{end}}
{{if and $.CanDisable (not .Self)}}<div class="userkit-switch"><label for="userkit-active-{{.ID}}">{{t "userkit_enabled"}}</label><div class="tswitch"><input type="checkbox" class="tswitch-input" id="userkit-active-{{.ID}}" name="active" value="1"{{if not .Disabled}} checked{{end}}><label for="userkit-active-{{.ID}}" class="tswitch-label"><div class="ball"></div></label></div></div>{{end}}
{{template "foot" "userkit_save"}}</form>
{{if or $.Reset .Actions}}<div class="userkit-extra">{{if $.Reset}}<a href="#userkit-reset-{{.ID}}" class="btn btn-sm btn-secondary">{{t "userkit_reset"}}</a>{{end}}{{range .Actions}}<a href="#userkit-{{.Key}}-{{$u.ID}}" class="btn btn-sm btn-secondary">{{.Label}}</a>{{end}}</div>{{end}}</div></div>
{{if $.Reset}}<div id="userkit-reset-{{.ID}}" class="modal">{{template "head"}}<div class="modal-content card">{{template "title" (t "userkit_reset")}}<p class="userkit-note">{{.Email}}</p><p>{{t "userkit_reset_confirm"}}</p>
<form method="post" action="{{$.Base}}/reset"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}">{{template "foot" "userkit_confirm"}}</form></div></div>{{end}}
{{range .Actions}}<div id="userkit-{{.Key}}-{{$u.ID}}" class="modal">{{template "head"}}<div class="modal-content card">{{template "title" .Label}}<p class="userkit-note">{{$u.Email}}</p><p>{{fill .Confirm $u.Email}}</p>
<form method="post" action="{{$.Base}}/{{.Key}}"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{$u.ID}}">{{template "foot" "userkit_confirm"}}</form></div></div>{{end}}
{{if not .Self}}<div id="userkit-delete-{{.ID}}" class="modal">{{template "head"}}<div class="modal-content card">{{template "title" (t "userkit_delete")}}<p class="userkit-note">{{.Email}}</p><p>{{t "userkit_delete_confirm"}}</p>
<form method="post" action="{{$.Base}}/delete"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}">{{template "foot" "userkit_confirm"}}</form></div></div>{{end}}
{{end}}
<div id="userkit-add" class="modal">{{template "head"}}<div class="modal-content card">{{template "title" (t "userkit_add")}}
<form method="post" action="{{.Base}}/add" class="userkit-form"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
{{if .HasName}}<label>{{t "userkit_name"}}<input name="name" type="text"></label>{{end}}
<label>{{t "userkit_email"}}<input name="email" type="email" required autocomplete="off" spellcheck="false"></label>
<label>{{t "userkit_role"}}<select name="role">{{range .Roles}}<option value="{{.Name}}"{{if paged .Name}} data-pages{{end}}{{if eq .Name $.DefaultRole}} selected{{end}}>{{role .Name}}</option>{{end}}</select></label>
{{if .AddBoxes}}<div class="userkit-pages"><span>{{t "userkit_pages"}}</span>{{range .AddBoxes}}<div class="userkit-switch"><label for="userkit-page-new-{{.Key}}">{{.Label}}</label><div class="tswitch"><input type="checkbox" class="tswitch-input" id="userkit-page-new-{{.Key}}" name="pages" value="{{.Key}}"{{if .On}} checked{{end}}><label for="userkit-page-new-{{.Key}}" class="tswitch-label"><div class="ball"></div></label></div></div>{{end}}</div>{{end}}
{{.AddFields}}
{{if .Password}}<label>{{t "userkit_password"}}<input name="password" type="password" autocomplete="new-password" required></label>{{end}}
{{template "foot" "userkit_create"}}</form></div></div>`
