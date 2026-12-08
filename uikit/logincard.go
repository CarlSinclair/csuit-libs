package uikit

import (
	"bytes"
	"html/template"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type LoginLang struct {
	Code     string
	Label    string
	Selected bool
}

type LoginLink struct {
	Href  string
	Title string
}

type LoginCard struct {
	Brand      string
	Logo       string
	Email      string
	Password   string
	Reveal     string
	Code       string
	CodeHint   string
	SignIn     string
	MagicLink  string
	Passkey    string
	SSO        string
	SSOHref    string
	Demo       string
	ShowDemo   bool
	Or         string
	Error      string
	Stay       template.HTML
	Langs      []LoginLang
	LangLabel  string
	Legal      []LoginLink
	LegalLabel string
	Icons      string
}

const loginCardTemplate = `{{define "logincard"}}{{$i := .Icons}}<main class="auth-shell"><div class="card text-center">
<h1 class="brand"><img class="logo logo-lg" src="{{.Logo}}" alt="{{.Brand}}" width="64" height="64"></h1>
<form id="login-form" method="post" action="#" novalidate>
<div class="form-group"><label for="login-email">{{.Email}}</label><div class="input-group login"><svg class="field-icon"><use href="{{$i}}#fa-envelope"></use></svg><input id="login-email" name="email" type="email" required autocomplete="username" maxlength="254"></div></div>
<div class="form-group"><label for="login-pass">{{.Password}}</label><div class="input-group login pass-wrapper"><svg class="field-icon"><use href="{{$i}}#fa-lock"></use></svg><input id="login-pass" name="password" type="password" required autocomplete="current-password" maxlength="72"><button type="button" class="password-toggle" aria-label="{{.Reveal}}" title="{{.Reveal}}"><svg class="icon"><use href="{{$i}}#fa-eye-slash"></use></svg></button></div></div>
{{.Stay}}
<div class="form-group" id="login-code-group" hidden><label for="login-code">{{.Code}}</label><div class="input-group login"><svg class="field-icon"><use href="{{$i}}#fa-key"></use></svg><input id="login-code" name="code" type="text" autocomplete="one-time-code" inputmode="text"></div><small class="muted">{{.CodeHint}}</small></div>
<p class="notice err" id="login-error" role="alert"{{if not .Error}} hidden{{end}}>{{.Error}}</p>
<button class="btn w-100" type="submit">{{.SignIn}}</button>
</form>
<div class="auth-or"><span>{{.Or}}</span></div>
<button type="button" class="btn btn-ghost w-100" id="login-passkey" hidden><svg class="icon icon-btn"><use href="{{$i}}#fa-key"></use></svg>{{.Passkey}}</button>
<button type="button" class="btn btn-ghost w-100 mt-10" id="login-magic"><svg class="icon icon-btn"><use href="{{$i}}#fa-envelope"></use></svg>{{.MagicLink}}</button>
<a class="btn btn-ghost w-100 mt-10" id="login-sso" href="{{.SSOHref}}" data-stay-link hidden>{{.SSO}}</a>
{{if .ShowDemo}}<button type="button" class="btn btn-ghost w-100 mt-10" id="login-demo">{{.Demo}}</button>{{end}}
{{if .Langs}}<div class="tools"><select id="login-lang" aria-label="{{.LangLabel}}" title="{{.LangLabel}}">{{range .Langs}}<option value="{{.Code}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>{{end}}
{{if .Legal}}<nav class="legal-links" aria-label="{{.LegalLabel}}">{{range .Legal}}<a href="{{.Href}}">{{.Title}}</a>{{end}}</nav>{{end}}
</div></main>
<script src="/static/ui/ui-password.js" defer></script>{{end}}`

var loginTmpl = template.Must(template.New("login").Parse(loginCardTemplate))

func RenderLoginCard(c LoginCard) template.HTML {
	c.Icons = icons(c.Icons)
	var b bytes.Buffer
	if err := loginTmpl.ExecuteTemplate(&b, "logincard", c); err != nil {
		logger.Error("uikit: rendering the login card failed: %v", err)
		return template.HTML("<!-- uikit: login card failed -->")
	}
	return template.HTML(b.String())
}
