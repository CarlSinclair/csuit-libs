package uikit

import (
	"bytes"
	"embed"
	"encoding/json"
	"html/template"
	"strings"
	"sync"

	"github.com/CarlSinclair/csuit-libs/logger"
)

//go:embed login_locales/*.json
var loginLocaleFS embed.FS

var (
	loginOnce sync.Once
	loginCat  map[string]map[string]string
)

func loadLoginStrings() {
	loginCat = map[string]map[string]string{}
	list, err := loginLocaleFS.ReadDir("login_locales")
	if err != nil {
		logger.Error("uikit: reading login locales failed: %v", err)
		return
	}
	for _, f := range list {
		b, err := loginLocaleFS.ReadFile("login_locales/" + f.Name())
		if err != nil {
			logger.Error("uikit: reading login locale %s failed: %v", f.Name(), err)
			continue
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			logger.Error("uikit: parsing login locale %s failed: %v", f.Name(), err)
			continue
		}
		loginCat[strings.TrimSuffix(f.Name(), ".json")] = m
	}
}

func loginStrings(lang string) map[string]string {
	loginOnce.Do(loadLoginStrings)
	lang = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(lang, "_", "-")))
	if m, ok := loginCat[lang]; ok {
		return m
	}
	if i := strings.Index(lang, "-"); i > 0 {
		if m, ok := loginCat[lang[:i]]; ok {
			return m
		}
	}
	return loginCat["en"]
}

// LoginForm is the one password sign-in form every app renders: email,
// password, captcha, stay signed in, passkey, magic link, optional SSO and
// Telegram. The wording comes from the lib's own catalog by Lang, so an app
// supplies no strings except the SSO label. The surrounding card, heading,
// footer and the forgot-password dialog stay with the app.
type LoginForm struct {
	Lang       string
	CSRF       string
	Action     string
	FormID     string
	Attrs      template.HTMLAttr
	ForgotHref string
	Email      string
	Stay       template.HTML
	SSO        bool
	SSOHref    string
	SSOLabel   string
	Telegram   bool
	Widget     bool
	NoCaptcha  bool
	NoMagic    bool
	Handles    bool
	NoPassword bool
	NoPasskey  bool
	Icons      string
	T          map[string]string
}

const loginFormTemplate = `{{define "captchawidget"}}{{$i := .Icons}}{{$t := .T}}<div class="captcha-game-container{{if .Widget}} widget-captcha{{end}}" data-msg-expired="{{index $t "lf_captcha_expired"}}" data-msg-busy="{{index $t "lf_captcha_securing"}}" data-msg-secured="{{index $t "lf_captcha_secured"}}" data-tooltip-disabled="{{index $t "lf_captcha_disabled"}}" aria-live="polite">
<div class="captcha-game-view"><div class="captcha-game-card">
<div class="captcha-instructions"><p>{{index $t "lf_captcha_instr"}}</p><button type="button" class="btn btn-secondary refresh-captcha-btn" aria-label="{{index $t "lf_captcha_refresh_aria"}}" title="{{index $t "lf_captcha_refresh_aria"}}"><svg class="icon"><use href="{{$i}}#fa-sync"></use></svg><span>{{index $t "lf_captcha_refresh"}}</span></button></div>
<div class="captcha-game-controls"><div class="captcha-image-wrapper" role="button" aria-label="{{index $t "lf_captcha_drag"}}" tabindex="0"><img class="captcha-image-main" alt="{{index $t "lf_captcha_alt"}}"></div>
<div class="captcha-slider-container"><input type="range" min="0" max="360" value="0" class="captcha-slider" aria-label="{{index $t "lf_captcha_slider"}}"></div>
<input type="hidden" name="captcha_id" value=""><input type="hidden" name="pow_nonce" value=""></div></div></div>
<div class="captcha-success-view" aria-hidden="true"><div class="icon" aria-hidden="true"><svg class="icon"><use href="{{$i}}#fa-check-circle"></use></svg></div><p>{{index $t "lf_captcha_verified"}}</p></div></div>{{end}}{{define "loginform"}}{{$i := .Icons}}{{$t := .T}}<form action="{{.Action}}" method="POST" autocomplete="on"{{if .FormID}} id="{{.FormID}}"{{end}} data-magic-form{{.Attrs}}>
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="action" value="{{if .NoPassword}}magic{{else}}password{{end}}">
<div class="form-group"><label for="auth_email">{{if .Handles}}{{index $t "lf_id"}}{{else}}{{index $t "lf_email"}}{{end}}</label><div class="input-group login"><svg class="field-icon"><use href="{{$i}}#fa-envelope"></use></svg><input type="{{if .Handles}}text{{else}}email{{end}}" id="auth_email" name="email" value="{{.Email}}" autocomplete="username" required autofocus></div></div>
{{if not .NoPassword}}<div class="form-group"><div class="auth-forgot"><label for="password_input">{{index $t "lf_password"}}</label><a href="{{.ForgotHref}}" class="text-primary no-underline"><small>{{index $t "lf_forgot"}}</small></a></div>
<div class="input-group login pass-wrapper"><svg class="field-icon"><use href="{{$i}}#fa-lock"></use></svg><input type="password" id="password_input" name="password" autocomplete="current-password"><button type="button" class="password-toggle" aria-label="{{index $t "lf_toggle"}}"><svg class="icon"><use href="{{$i}}#fa-eye-slash"></use></svg></button></div></div>{{end}}
{{if not .NoCaptcha}}{{template "captchawidget" .}}{{end}}
{{.Stay}}
<button type="submit" class="btn w-100">{{if .NoPassword}}{{index $t "lf_magic"}}{{else}}{{index $t "lf_sign_in"}}{{end}}</button>
<div class="auth-or"><span>{{index $t "lf_or"}}</span></div>
{{if not .NoPasskey}}<button type="button" class="btn btn-ghost w-100 mb-10" data-passkey-login data-csrf="{{.CSRF}}" data-msg-cancelled="{{index $t "lf_passkey_cancelled"}}" data-msg-error="{{index $t "lf_passkey_error"}}"><svg class="icon icon-btn"><use href="{{$i}}#fa-key"></use></svg>{{index $t "lf_passkey"}}</button>
<p class="text-error text-center" data-passkey-error hidden></p>{{end}}
{{if not .NoMagic}}<button type="button" class="btn btn-ghost w-100" data-magic-trigger><svg class="icon icon-btn"><use href="{{$i}}#fa-envelope"></use></svg>{{index $t "lf_magic"}}</button>
<dialog class="auth-confirm" data-magic-confirm><h3>{{index $t "lf_magic_title"}}</h3><p>{{index $t "lf_magic_body"}}</p><p class="auth-confirm-email" data-magic-email></p><div class="auth-confirm-actions"><button type="button" class="btn btn-secondary" data-magic-cancel>{{index $t "lf_magic_cancel"}}</button><button type="button" class="btn" data-magic-send>{{index $t "lf_magic_send"}}</button></div></dialog>{{end}}
{{if .SSO}}<a class="btn btn-ghost w-100 mt-20" href="{{.SSOHref}}" data-stay-link>{{.SSOLabel}}</a>{{end}}
{{if .Telegram}}<div data-tg-scope><button type="button" class="btn btn-ghost w-100 mt-20" data-tg-login data-msg-waiting="{{index $t "lf_tg_waiting"}}" data-msg-awaiting="{{index $t "lf_tg_awaiting"}}" data-msg-rejected="{{index $t "lf_tg_rejected"}}" data-msg-expired="{{index $t "lf_tg_expired"}}" data-msg-error="{{index $t "lf_tg_error"}}"><svg class="icon icon-btn"><use href="{{$i}}#fa-telegram"></use></svg>{{index $t "lf_tg_btn"}}</button>
<div class="mt-10 text-center" data-tg-status hidden><p class="opacity-70" data-tg-status-text></p><a href="#" data-tg-web hidden target="_blank" rel="noopener">{{index $t "lf_tg_web"}}</a></div>
<dialog class="auth-confirm" data-tg-confirm><h3>{{index $t "lf_tg_confirm_title"}}</h3><p>{{index $t "lf_tg_confirm_body"}}</p><div class="auth-confirm-actions"><button type="button" class="btn btn-secondary" data-tg-cancel>{{index $t "lf_magic_cancel"}}</button><button type="button" class="btn" data-tg-go>{{index $t "lf_tg_confirm_go"}}</button></div></dialog></div>{{end}}
</form>{{end}}`

var loginFormTmpl = template.Must(template.New("loginform").Parse(loginFormTemplate))

// RenderLoginForm renders the shared sign-in form. The page must load
// ui-password.js, ui-login.js (magic link and Telegram), captcha.js and
// passkey.js.
func RenderCaptcha(lang string, widget bool) template.HTML {
	f := LoginForm{Lang: lang, Widget: widget, Icons: icons(""), T: loginStrings(lang)}
	var b bytes.Buffer
	if err := loginFormTmpl.ExecuteTemplate(&b, "captchawidget", f); err != nil {
		logger.Error("uikit: rendering the captcha widget failed: %v", err)
		return template.HTML("<!-- uikit: captcha widget failed -->")
	}
	return template.HTML(b.String())
}

func RenderLoginForm(f LoginForm) template.HTML {
	f.Icons = icons(f.Icons)
	f.T = loginStrings(f.Lang)
	if f.Action == "" {
		f.Action = "/login"
	}
	if f.ForgotHref == "" {
		f.ForgotHref = "#modal-forgot"
	}
	var b bytes.Buffer
	if err := loginFormTmpl.ExecuteTemplate(&b, "loginform", f); err != nil {
		logger.Error("uikit: rendering the login form failed: %v", err)
		return template.HTML("<!-- uikit: login form failed -->")
	}
	return template.HTML(b.String())
}
