package uikit

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const DefaultIcons = SharedIcons

type NavItem struct {
	Label   string
	Href    string
	Icon    string
	Active  bool
	TourKey string
}

type NavGroup struct {
	Label string
	Items []NavItem
}

type Sidebar struct {
	Home       string
	Logo       string
	Name       string
	Groups     []NavGroup
	MenuLabel  string
	Icons      string
	LiveRegion string
}

type MenuItem struct {
	Label      string
	Href       string
	Icon       string
	TourReplay string
	Divider    bool
	Form       bool
	Method     string
	CSRF       string
	CSRFField  string
}

type Account struct {
	Label     string
	Name      string
	Avatar    string
	TourNav   string
	Items     []MenuItem
	Icons     string
	AriaLabel string
}

// Brand is the app logo at the top left. Pages with a sidebar show it there instead.
// The name is only visible on desktop widths and labels the link on the others.
type Brand struct {
	Href string
	Logo string
	Name string
}

type Topbar struct {
	Brand      *Brand
	MenuLabel  string
	ThemeLabel string
	Extra      template.HTML
	Account    *Account
	Icons      string
	HasSidebar bool
	Login      *MenuItem
}

type Tab struct {
	Key   string
	Label string
	Icon  string
}

type Tabs struct {
	ID     string
	Active string
	Tabs   []Tab
	Icons  string
}

const shellTemplates = `
{{define "icon"}}{{if .Name}}<svg class="icon icon-16 mr-8"><use href="{{.Base}}#fa-{{.Name}}"></use></svg>{{end}}{{end}}

{{define "topbar"}}{{template "topbar_head" .}}{{.Extra}}{{template "topbar_tail" .}}{{end}}

{{define "topbar_head"}}{{with .Brand}}<nav class="app-brand"><a href="{{.Href}}" aria-label="{{.Name}}"><img src="{{.Logo}}" alt=""><span>{{.Name}}</span></a></nav>{{end}}{{if .HasSidebar}}<button type="button" class="admin-topbar-nav-toggle" data-admin-sidebar-toggle aria-controls="admin-sidebar" aria-expanded="true" aria-label="{{.MenuLabel}}" title="{{.MenuLabel}}"><svg class="icon icon-white icon-20"><use href="{{.Icons}}#fa-menu"></use></svg></button>{{end}}
<div class="fixed-top-corner fixed-auth-area" data-sync="ui-topbar">{{end}}

{{define "dswitch"}}<div id="dark-switch"><input type="checkbox" class="dswitch" id="dswitch"><label for="dswitch" class="dswitch-label" aria-label="{{.Label}}"><svg class="icon fa fa-moon"><use href="{{.Icons}}#fa-moon"></use></svg><svg class="icon fa fa-sun"><use href="{{.Icons}}#fa-sun"></use></svg><div class="ball"></div></label></div>{{end}}

{{define "topbar_tail"}}{{template "dswitch" (dsArg .ThemeLabel .Icons)}}
{{with .Account}}{{template "account" .}}{{else}}{{with .Login}}<a href="{{.Href}}" class="btn btn-sm btn-secondary btn-rounded">{{if .Icon}}<svg class="icon icon-white mr-5"><use href="{{$.Icons}}#fa-{{.Icon}}"></use></svg>{{end}}{{.Label}}</a>{{end}}{{end}}
</div>
{{end}}

{{define "account"}}
<details class="account-dropdown"><summary class="btn btn-sm btn-secondary btn-rounded account-dropdown-button"{{if .TourNav}} data-tour-nav="{{.TourNav}}"{{end}} aria-label="{{.AriaLabel}}">
{{if .Avatar}}<img class="account-avatar" src="{{.Avatar}}" alt="">{{else}}<svg class="icon icon-white mr-5"><use href="{{.Icons}}#fa-user"></use></svg>{{end}}
<span class="account-name">{{.Name}}</span><svg class="icon icon-white account-caret"><use href="{{.Icons}}#fa-chevron-down"></use></svg></summary>
<div class="account-dropdown-menu">
{{range .Items}}{{if .Divider}}<div class="account-dropdown-divider"></div>{{else if .Form}}<form method="{{if .Method}}{{.Method}}{{else}}post{{end}}" action="{{.Href}}" class="account-dropdown-form"><input type="hidden" name="{{if .CSRFField}}{{.CSRFField}}{{else}}csrf_token{{end}}" value="{{.CSRF}}"><button type="submit" class="account-dropdown-item">{{template "icon" (iconArg .Icon $.Icons)}}{{.Label}}</button></form>{{else}}<a href="{{.Href}}" class="account-dropdown-item"{{if .TourReplay}} data-tour-replay="{{.TourReplay}}"{{end}}>{{template "icon" (iconArg .Icon $.Icons)}}{{.Label}}</a>{{end}}{{end}}
</div></details>
{{end}}

{{define "navitems"}}{{$ic := .Icons}}{{range .Items}}<a href="{{.Href}}"{{if .TourKey}} data-tour-nav="{{.TourKey}}"{{end}}{{if .Active}} class="is-active" aria-current="page"{{end}}>{{template "icon" (iconArg .Icon $ic)}}{{.Label}}</a>{{end}}{{end}}

{{define "sidebar"}}
<aside id="admin-sidebar" class="admin-sidebar admin-shell-offset" data-sync="ui-sidebar">
<div class="sidebar-header"><a href="{{.Home}}" class="no-underline">{{if .Logo}}<img src="{{.Logo}}" alt="{{.Name}}" class="sidebar-logo">{{end}}<h2>{{.Name}}</h2></a></div>
<nav class="sidebar-nav-shell"{{if .LiveRegion}} data-sync="{{.LiveRegion}}"{{end}}>
{{range .Groups}}{{if .Items}}{{if .Label}}<details class="sidebar-group" open><summary class="sidebar-group-summary" data-sidebar-group-toggle="1"><span>{{.Label}}</span><svg class="icon icon-14 ml-auto"><use href="{{$.Icons}}#fa-chevron-down"></use></svg></summary>
<div class="sidebar-group-links">{{template "navitems" (navArg .Items $.Icons)}}</div></details>{{else}}<div class="sidebar-group-links">{{template "navitems" (navArg .Items $.Icons)}}</div>{{end}}{{end}}
{{end}}
</nav></aside>
{{end}}

{{define "tabs"}}
<div class="ui-tabs" id="{{.ID}}">{{range $i, $t := .Tabs}}<input class="ui-tab-input" type="radio" name="{{$.ID}}-tab" id="{{$.ID}}-{{$t.Key}}" data-tab="{{$t.Key}}"{{if eq $t.Key $.Active}} checked{{end}}>{{end}}
<div class="ui-tab-list" role="tablist">{{range .Tabs}}<label for="{{$.ID}}-{{.Key}}" role="tab" data-tab="{{.Key}}">{{template "icon" (iconArg .Icon $.Icons)}}{{.Label}}</label>{{end}}</div>
<div class="ui-tab-panels">
{{end}}
`

type dsData struct{ Label, Icons string }

func dsArg(label, icons string) dsData { return dsData{Label: label, Icons: icons} }

type navData struct {
	Items []NavItem
	Icons string
}

func navArg(items []NavItem, icons string) navData { return navData{Items: items, Icons: icons} }

type iconData struct{ Name, Base string }

func iconArg(name, base string) iconData {
	if base == "" {
		base = DefaultIcons
	}
	return iconData{Name: name, Base: base}
}

var shellTmpl = template.Must(template.New("uikit").Funcs(template.FuncMap{"iconArg": iconArg, "navArg": navArg, "dsArg": dsArg}).Parse(shellTemplates))

func render(name string, data any) template.HTML {
	var b bytes.Buffer
	if err := shellTmpl.ExecuteTemplate(&b, name, data); err != nil {
		logger.Error("uikit: rendering %s failed: %v", name, err)
		return template.HTML(fmt.Sprintf("<!-- uikit: %s failed -->", template.HTMLEscapeString(name)))
	}
	return template.HTML(b.String())
}

func icons(s string) string {
	if s == "" {
		return DefaultIcons
	}
	return s
}

func RenderTopbar(t Topbar) template.HTML {
	t.Icons = icons(t.Icons)
	if t.Account != nil {
		t.Account.Icons = t.Icons
	}
	return render("topbar", t)
}

func RenderDSwitch(label, iconBase string) template.HTML {
	return render("dswitch", dsData{Label: label, Icons: icons(iconBase)})
}

func RenderTopbarStart(t Topbar) template.HTML {
	t.Icons = icons(t.Icons)
	return render("topbar_head", t)
}

func RenderTopbarEnd(t Topbar) template.HTML {
	t.Icons = icons(t.Icons)
	if t.Account != nil {
		t.Account.Icons = t.Icons
	}
	return render("topbar_tail", t)
}

func RenderSidebar(s Sidebar) template.HTML {
	s.Icons = icons(s.Icons)
	return render("sidebar", s)
}

func TabsStart(t Tabs) template.HTML {
	t.Icons = icons(t.Icons)
	if t.Active == "" && len(t.Tabs) > 0 {
		t.Active = t.Tabs[0].Key
	}
	return render("tabs", t)
}

func TabsEnd() template.HTML { return template.HTML("</div></div>") }

func FuncMap() template.FuncMap {
	return template.FuncMap{
		"uiVersion": Version,
		"uiReauth": func(lang, email, action, login string) template.HTML {
			return RenderReauthModal(ReauthModal{Lang: lang, Email: email, Action: action, Login: login})
		},
		"uiCaptcha": func(lang string) template.HTML { return RenderCaptcha(lang, false) },
		"uiTopbar":  RenderTopbar,
		"uiSidebar": RenderSidebar,
		"uiTabs":    func(id, active string) Tabs { return Tabs{ID: id, Active: active} },
		"uiTabAdd": func(t Tabs, key, label, icon string) Tabs {
			t.Tabs = append(append([]Tab(nil), t.Tabs...), Tab{Key: key, Label: label, Icon: icon})
			return t
		},
		"uiSB": func(home, logo, name string) Sidebar { return Sidebar{Home: home, Logo: logo, Name: name} },
		"uiSBGroup": func(s Sidebar, label string) Sidebar {
			s.Groups = append(append([]NavGroup(nil), s.Groups...), NavGroup{Label: label})
			return s
		},
		"uiSBItem": func(s Sidebar, href, icon, label, tourKey string, active bool) Sidebar {
			if len(s.Groups) == 0 {
				s.Groups = []NavGroup{{}}
			}
			groups := append([]NavGroup(nil), s.Groups...)
			last := &groups[len(groups)-1]
			last.Items = append(append([]NavItem(nil), last.Items...), NavItem{Label: label, Href: href, Icon: icon, TourKey: tourKey, Active: active})
			s.Groups = groups
			return s
		},
		"uiSBIcons": func(s Sidebar, icons string) Sidebar { s.Icons = icons; return s },
		"uiSBLive":  func(s Sidebar, region string) Sidebar { s.LiveRegion = region; return s },
		"uiTB": func(menuLabel, themeLabel, icons string, hasSidebar bool) Topbar {
			return Topbar{MenuLabel: menuLabel, ThemeLabel: themeLabel, Icons: icons, HasSidebar: hasSidebar}
		},
		"uiTBBrand": func(t Topbar, href, logo, name string) Topbar {
			t.Brand = &Brand{Href: href, Logo: logo, Name: name}
			return t
		},
		"uiDSwitch":     RenderDSwitch,
		"uiTopbarStart": RenderTopbarStart,
		"uiTopbarEnd":   RenderTopbarEnd,
		"uiTBExtra":     func(t Topbar, h template.HTML) Topbar { t.Extra = h; return t },
		"uiTBAccount": func(t Topbar, name, label, tourNav string) Topbar {
			t.Account = &Account{Name: name, AriaLabel: label, TourNav: tourNav}
			return t
		},
		"uiTBItem": func(t Topbar, label, href, icon, tourReplay string) Topbar {
			if t.Account == nil {
				return t
			}
			a := *t.Account
			a.Items = append(append([]MenuItem(nil), a.Items...), MenuItem{Label: label, Href: href, Icon: icon, TourReplay: tourReplay})
			t.Account = &a
			return t
		},
		"uiTBAvatar": func(t Topbar, url string) Topbar {
			if t.Account != nil {
				a := *t.Account
				a.Avatar = url
				t.Account = &a
			}
			return t
		},
		"uiTBFormField": func(t Topbar, label, action, icon, csrf, field string) Topbar {
			if t.Account == nil {
				return t
			}
			a := *t.Account
			a.Items = append(append([]MenuItem(nil), a.Items...), MenuItem{Label: label, Href: action, Icon: icon, Form: true, CSRF: csrf, CSRFField: field})
			t.Account = &a
			return t
		},
		"uiTBForm": func(t Topbar, label, action, icon, csrf string) Topbar {
			if t.Account == nil {
				return t
			}
			a := *t.Account
			a.Items = append(append([]MenuItem(nil), a.Items...), MenuItem{Label: label, Href: action, Icon: icon, Form: true, CSRF: csrf})
			t.Account = &a
			return t
		},
		"uiTBLogin": func(t Topbar, label, href, icon string) Topbar {
			t.Login = &MenuItem{Label: label, Href: href, Icon: icon}
			return t
		},
		"uiTBDivider": func(t Topbar) Topbar {
			if t.Account == nil {
				return t
			}
			a := *t.Account
			a.Items = append(append([]MenuItem(nil), a.Items...), MenuItem{Divider: true})
			t.Account = &a
			return t
		},
		"uiDanger":     RenderDanger,
		"uiHint":       Hint,
		"uiHintDemo":   HintDemo,
		"uiModuleLock": ModuleLock,
		"uiModal":      RenderModal,
		"uiDict":       Dict,
		"uiAttrs":      Attrs,
		"uiTabsStart":  TabsStart,
		"uiTabsEnd":    TabsEnd,
	}
}

func Dict(kv ...any) (map[string]any, error) {
	if len(kv)%2 != 0 {
		return nil, fmt.Errorf("uikit: uiDict needs key/value pairs, got %d arguments", len(kv))
	}
	m := make(map[string]any, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			return nil, fmt.Errorf("uikit: uiDict key %d is %T, want string", i/2, kv[i])
		}
		m[k] = kv[i+1]
	}
	return m, nil
}

func Attrs(kv ...string) template.HTMLAttr {
	var b strings.Builder
	for i := 0; i+1 < len(kv); i += 2 {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(template.HTMLEscapeString(kv[i]))
		if kv[i+1] != "" {
			b.WriteString(`="` + template.HTMLEscapeString(kv[i+1]) + `"`)
		}
	}
	return template.HTMLAttr(b.String())
}
