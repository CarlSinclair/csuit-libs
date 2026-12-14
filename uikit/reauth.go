package uikit

import (
	"bytes"
	"html/template"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// ReauthModal is the sign-in dialog shown when a session ends under a page
// that is still open. The page must load ui-reauth.js.
type ReauthModal struct {
	Lang    string
	Action  string
	Login   string
	Email   string
	Handles bool
	Icons   string
	T       map[string]string
}

const reauthTemplate = `{{define "reauth"}}{{$i := .Icons}}{{$t := .T}}<div id="ui-reauth" class="modal" data-action="{{.Action}}" data-login="{{.Login}}" data-exclude="{{.Action}}"><div class="modal-content modal-auth">
<h2 class="text-center mt-0">{{index $t "rr_title"}}</h2>
<p class="text-center opacity-70">{{index $t "rr_body"}}</p>
<div class="alert alert-error" hidden data-reauth-error role="alert" data-msg-invalid_credentials="{{index $t "rr_invalid_credentials"}}" data-msg-account_disabled="{{index $t "rr_account_disabled"}}" data-msg-rate_limited="{{index $t "rr_rate_limited"}}" data-msg-network="{{index $t "rr_network"}}" data-msg-default="{{index $t "rr_system_error"}}"></div>
<form data-reauth-form autocomplete="on">
<div class="form-group"><label>{{if .Handles}}{{index $t "lf_id"}}{{else}}{{index $t "lf_email"}}{{end}}</label><div class="input-group login"><svg class="field-icon"><use href="{{$i}}#fa-envelope"></use></svg><input type="{{if .Handles}}text{{else}}email{{end}}" name="email" value="{{.Email}}" autocomplete="username" required></div></div>
<div class="form-group"><label>{{index $t "lf_password"}}</label><div class="input-group login pass-wrapper"><svg class="field-icon"><use href="{{$i}}#fa-lock"></use></svg><input type="password" name="password" autocomplete="current-password" required><button type="button" class="password-toggle" aria-label="{{index $t "lf_toggle"}}"><svg class="icon"><use href="{{$i}}#fa-eye-slash"></use></svg></button></div></div>
<button type="submit" class="btn w-100">{{index $t "rr_submit"}}</button>
</form>
<p class="text-center mt-20"><a href="{{.Login}}" data-ajax="off">{{index $t "rr_login"}}</a></p>
</div></div>{{end}}`

var reauthTmpl = template.Must(template.New("reauth").Parse(reauthTemplate))

// RenderReauthModal renders the dialog for an authenticated layout. Action is
// the app's authkit.Reauth endpoint and Login its sign-in page.
func RenderReauthModal(m ReauthModal) template.HTML {
	m.Icons = icons(m.Icons)
	m.T = loginStrings(m.Lang)
	var b bytes.Buffer
	if err := reauthTmpl.ExecuteTemplate(&b, "reauth", m); err != nil {
		logger.Error("uikit: rendering the reauth dialog failed: %v", err)
		return template.HTML("<!-- uikit: reauth dialog failed -->")
	}
	return template.HTML(b.String())
}
