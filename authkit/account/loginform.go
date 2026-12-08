package account

import (
	"html/template"
	"net/http"

	"github.com/CarlSinclair/csuit-libs/csrfkit"
	"github.com/CarlSinclair/csuit-libs/uikit"
)

// LoginOptions tunes the shared sign-in form for one page.
type LoginOptions struct {
	Lang       string
	Email      string
	SSO        bool
	SSOHref    string
	SSOLabel   string
	NoCaptcha  bool
	NoMagic    bool
	NoPassword bool
}

// LoginForm renders the one shared sign-in form wired to this kit: password
// and sign-in link post to /auth/password, Telegram and passkey use the kit's
// routes, and the captcha uses the hosted widget routes.
func (k *Kit) LoginForm(r *http.Request, o LoginOptions) template.HTML {
	if k.SSOReady() && !o.SSO {
		o.SSO = true
		o.SSOHref = "/sso/start"
		o.SSOLabel = k.cfg.T(o.Lang, "acct.login_sso_btn")
	}
	return uikit.RenderLoginForm(uikit.LoginForm{
		Lang:       o.Lang,
		CSRF:       csrfkit.Token(r),
		Action:     "/auth/password",
		FormID:     "login-form",
		Email:      o.Email,
		Stay:       k.StaySelect(r, o.Lang),
		SSO:        o.SSO,
		SSOHref:    o.SSOHref,
		SSOLabel:   o.SSOLabel,
		Telegram:   k.TelegramReady(),
		Widget:     true,
		NoCaptcha:  o.NoCaptcha,
		NoMagic:    o.NoMagic,
		NoPassword: o.NoPassword,
		Handles:    k.cfg.Handles,
	})
}
