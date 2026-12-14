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
	NoCaptcha  bool
	NoMagic    bool
	NoPassword bool
}

// LoginForm renders the one shared sign-in form wired to this kit: password
// and sign-in link post to /auth/password, Telegram and passkey use the kit's
// routes, and the captcha uses the hosted widget routes.
func (k *Kit) LoginForm(r *http.Request, o LoginOptions) template.HTML {
	return uikit.RenderLoginForm(uikit.LoginForm{
		Lang:       o.Lang,
		CSRF:       csrfkit.Token(r),
		Action:     "/auth/password",
		FormID:     "login-form",
		Email:      o.Email,
		Stay:       k.StaySelect(r, o.Lang),
		Telegram:   k.TelegramReady(),
		Widget:     true,
		NoCaptcha:  o.NoCaptcha,
		NoMagic:    o.NoMagic,
		NoPassword: o.NoPassword,
		Handles:    k.cfg.Handles,
	})
}
