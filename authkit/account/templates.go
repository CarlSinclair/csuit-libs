package account

import "html/template"

type SecurityView struct {
	Lang    string
	CSRF    string
	Sec     Security
	Profile template.HTML
}

type StepView struct {
	Lang     string
	CSRF     string
	Err      string
	TOTP     bool
	Telegram bool
	Email    bool
	Passkey  bool
	Password bool
	All      bool
}

type LoginView struct {
	Lang     string
	CSRF     string
	Telegram bool
	SSO      bool
	Handles  bool
	Stay     template.HTML
}

var _ = template.HTML("")

const Templates = `
{{define "acct_login_password"}}<form method="post" action="/auth/password" class="stack"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<div class="form-group"><label>{{if .Handles}}{{t .Lang "acct.login_id"}}{{else}}{{t .Lang "acct.email"}}{{end}}</label><div class="input-group login"><svg class="field-icon"><use href="/static/ui/ui-icons.svg#fa-envelope"></use></svg><input name="email" type="{{if .Handles}}text{{else}}email{{end}}" required autocomplete="username" maxlength="254"></div></div>
<div class="form-group"><label>{{t .Lang "tfa_password_label"}}</label><div class="input-group login pass-wrapper"><svg class="field-icon"><use href="/static/ui/ui-icons.svg#fa-lock"></use></svg><input name="password" type="password" required autocomplete="current-password" maxlength="72"><button type="button" class="password-toggle" aria-label="{{t .Lang "acct.toggle_password"}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-eye-slash"></use></svg></button></div></div>
{{.Stay}}
<button class="btn w-100" type="submit">{{t .Lang "acct.login_password_btn"}}</button>
</form><script src="/static/ui/ui-password.js" defer></script>{{end}}
{{define "acct_login_telegram"}}{{if .Telegram}}<div data-tg-scope><button type="button" class="btn btn-ghost w-100 mt-10" data-tg-login data-method="POST" data-csrf="{{$.CSRF}}" data-start="/auth/telegram/start" data-poll="/auth/telegram/poll" data-msg-waiting="{{t .Lang "acct.tg_waiting"}}" data-msg-rejected="{{t .Lang "acct.tg_denied"}}" data-msg-expired="{{t .Lang "acct.tg_expired"}}" data-msg-error="{{t .Lang "acct.tg_failed"}}"><svg class="icon icon-btn"><use href="/static/ui/ui-icons.svg#fa-telegram"></use></svg>{{t .Lang "acct.login_telegram_btn"}}</button>
<div data-tg-status hidden><p class="notice" data-tg-status-text role="status"></p><a href="#" data-tg-web hidden target="_blank" rel="noopener">{{t .Lang "acct.tg_open_web"}}</a></div>
<script src="/static/ui/ui-login.js" defer></script></div>{{end}}{{end}}
{{define "acct_login_sso"}}{{if .SSO}}<a class="btn btn-ghost w-100 mt-10" href="/sso/start" data-stay-link>{{t .Lang "acct.login_sso_btn"}}</a>{{end}}{{end}}
{{define "acct_login_passkey"}}<div class="auth-or"><span>{{t .Lang "acct.login_or"}}</span></div>
<button type="button" class="btn btn-ghost w-100" data-passkey-login data-csrf="{{$.CSRF}}" data-msg-cancelled="{{t .Lang "acct.passkey_cancelled"}}" data-msg-error="{{t .Lang "acct.passkey_login_error"}}" data-msg-unsupported="{{t .Lang "acct.passkey_unsupported"}}" hidden><svg class="icon icon-btn"><use href="/static/ui/ui-icons.svg#fa-key"></use></svg>{{t .Lang "acct.login_passkey"}}</button>
<p class="notice err" id="passkey-error" role="alert" hidden></p>
<script src="/static/passkeys/passkey.js" defer></script>{{end}}
{{define "acct_captcha"}}<div class="captcha-game-container widget-captcha mb-20 mt-10" data-captcha-required="1" data-tooltip-disabled="{{t .Lang "acct.captcha_submit_disabled"}}" data-wait-label="{{t .Lang "acct.captcha_securing"}}" data-expired-label="{{t .Lang "acct.captcha_expired_refreshing"}}" aria-live="polite">
<div class="captcha-game-view"><div class="captcha-game-card">
<div class="captcha-instructions"><p>{{t .Lang "acct.captcha_instr_text"}}</p>
<button type="button" class="btn btn-secondary refresh-captcha-btn" aria-label="{{t .Lang "acct.captcha_refresh_aria"}}" title="{{t .Lang "acct.captcha_refresh_aria"}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-sync"></use></svg><span>{{t .Lang "acct.captcha_refresh_label"}}</span></button></div>
<div class="captcha-game-controls">
<div class="captcha-image-wrapper"><img class="captcha-image-main" alt=""></div>
<div class="captcha-slider-container"><input type="range" min="0" max="360" value="0" class="captcha-slider" aria-label="{{t .Lang "acct.captcha_slider_aria"}}"></div>
<input type="hidden" name="captcha_id" value="">
<input type="hidden" name="captcha_answer" value="">
</div></div></div>
<div class="captcha-success-view" aria-hidden="true"><div class="icon" aria-hidden="true"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-check-circle"></use></svg></div><p>{{t .Lang "acct.captcha_verified"}}</p></div>
</div>{{end}}
{{define "acct_step"}}<h1>{{t .Lang "acct.step_title"}}</h1>
<p class="lead">{{t .Lang "acct.step_intro"}}</p>
{{if .All}}<p class="muted">{{t .Lang "acct.step_all"}}</p>{{end}}
{{if .Err}}<p class="notice err" role="alert">{{t .Lang .Err}}</p>{{end}}
{{if .TOTP}}<form method="post" action="/auth/2fa/totp" class="stack"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="code" type="text" required autofocus autocomplete="one-time-code" maxlength="32"></div>
<button class="btn" type="submit">{{t .Lang "acct.step_verify"}}</button>
</form>{{end}}
{{if .Telegram}}<div class="stack">
<button type="button" class="btn btn-secondary" data-tfa-telegram data-start="/auth/2fa/telegram/start" data-poll="/auth/2fa/poll" data-msg-waiting="{{t .Lang "acct.tg_waiting"}}" data-msg-denied="{{t .Lang "acct.tg_denied"}}" data-msg-expired="{{t .Lang "acct.tg_expired"}}" data-msg-error="{{t .Lang "acct.tg_failed"}}">{{t .Lang "acct.tg_send"}}</button>
<p class="notice" data-tfa-status role="status" hidden></p>
</div>{{end}}
{{if .Email}}<div class="stack">
<button type="button" class="btn btn-secondary" data-tfa-telegram data-start="/auth/2fa/email/start" data-poll="/auth/2fa/poll" data-msg-waiting="{{t .Lang "tfa_login_email_sent"}}" data-msg-denied="{{t .Lang "acct.tg_denied"}}" data-msg-expired="{{t .Lang "acct.tg_expired"}}" data-msg-error="{{t .Lang "acct.email_failed"}}">{{t .Lang "tfa_login_email_btn"}}</button>
<p class="notice" data-tfa-status role="status" hidden></p>
</div>{{end}}
{{if .Passkey}}<div class="stack">
<button type="button" class="btn" data-passkey-step data-csrf="{{$.CSRF}}" data-begin="/auth/passkey/begin" data-finish="/auth/2fa/passkey/finish" data-msg-cancelled="{{t .Lang "acct.passkey_cancelled"}}" data-msg-error="{{t .Lang "acct.passkey_login_error"}}" data-msg-unsupported="{{t .Lang "acct.passkey_unsupported"}}">{{t .Lang "acct.step_passkey"}}</button>
<p class="notice err" data-passkey-error role="alert" hidden></p>
</div>{{end}}
{{if .Password}}<form method="post" action="/auth/2fa/password" class="stack"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<div class="form-group"><label>{{t .Lang "tfa_password_label"}}</label><input name="password" type="password" required autocomplete="current-password" maxlength="72"></div>
<button class="btn btn-secondary" type="submit">{{t .Lang "tfa_login_password_btn"}}</button>
</form>{{end}}
<p class="muted"><a href="/login">{{t .Lang "acct.step_cancel"}}</a></p>
<script src="/static/twofa/telegram.js" defer></script>
<script src="/static/twofa/passkey.js" defer></script>{{end}}
{{define "acct_recovery"}}<h1>{{t .Lang "acct.recovery_title"}}</h1>
<p>{{t .Lang "acct.recovery_body"}}</p>
<ul class="codes">{{range .Codes}}<li><code>{{.}}</code></li>{{end}}</ul>
<p><a href="/account">{{t .Lang "acct.recovery_done"}}</a></p>{{end}}
{{define "acct_tglink"}}<h1>{{t .Lang "acct.tg_link_title"}}</h1>
<p>{{t .Lang "acct.tg_link_body"}}</p>
<p><a class="btn" href="{{.URL}}" rel="noopener">{{t .Lang "acct.tg_open"}}</a></p>
<p><a href="/account">{{t .Lang "acct.recovery_done"}}</a></p>{{end}}
{{define "acct_link"}}<h1>{{t .Lang "tfa_link_title"}}</h1>
{{if eq .State "confirm"}}<p>{{t .Lang "tfa_link_body"}}</p>
<form method="post" action="/auth/2fa/email/link" class="stack"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="t" value="{{.Token}}"><button class="btn" type="submit">{{t .Lang "tfa_link_btn"}}</button></form>
{{else if eq .State "done"}}<p class="notice ok" role="status">{{t .Lang "tfa_link_done"}}</p>
{{else}}<p class="notice err" role="alert">{{t .Lang "tfa_link_invalid"}}</p>{{end}}{{end}}
{{define "acct_creds"}}
<article class="card">
<h2>{{t .Lang "acct.email"}}</h2>
<p>{{.Sec.Email}}</p>
<form method="post" action="/account/email" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<div class="form-group"><label>{{t .Lang "acct.email_new"}}</label><input name="email" type="email" maxlength="254" autocomplete="email" required></div>
{{if .Sec.TOTPOn}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>{{end}}
<p class="muted">{{t .Lang "acct.email_hint"}}</p>
<button class="btn btn-sm" type="submit">{{t .Lang "acct.email_send"}}</button>
</form>
</article>
<article class="card">
<h2>{{t .Lang "acct.password_title"}}</h2>
{{if not .Sec.HasPassword}}<p class="muted">{{t .Lang "tfa_no_password_warning"}}</p>{{end}}
<form method="post" action="/account/password" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
{{if .Sec.TOTPOn}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>{{end}}
<div class="form-group"><label>{{t .Lang "acct.password_new"}}</label><input name="new_password" type="password" autocomplete="new-password" minlength="10" maxlength="72" required></div>
<div class="form-group"><label>{{t .Lang "acct.password_repeat"}}</label><input name="new_password2" type="password" autocomplete="new-password" minlength="10" maxlength="72" required></div>
<button class="btn btn-sm" type="submit">{{t .Lang "acct.password_save"}}</button>
</form>
</article>
{{end}}
{{define "acct_security"}}{{if .Profile}}{{$tabs := uiTabs "acct-tabs" "profile"}}{{$tabs = uiTabAdd $tabs "profile" (t .Lang "acct.tab_profile") ""}}{{$tabs = uiTabAdd $tabs "security" (t .Lang "acct.security") ""}}{{uiTabsStart $tabs}}
<div>{{.Profile}}</div>
<div>{{template "acct_creds" .}}
<article class="card" id="totp">
<h2>{{t .Lang "tfa_method_totp"}}{{if .Sec.TOTPOn}} <span class="muted">{{t .Lang "acct.on"}}</span>{{end}}</h2>
{{if .Sec.TOTPOn}}<p class="muted">{{t .Lang "acct.recovery_left" "N" .Sec.RecoveryLeft}}</p>
<form method="post" action="/account/recovery" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}
<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>
<button class="btn btn-sm btn-secondary" type="submit">{{t .Lang "acct.recovery_btn"}}</button>
</form>
<form method="post" action="/account/totp/disable" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<p class="muted">{{t .Lang "confirm_disable_2fa"}}</p>
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}
<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>
<button class="btn btn-sm btn-danger" type="submit">{{t .Lang "totp_remove_btn"}}</button>
</form>
{{else if .Sec.TOTPSetup}}<p>{{t .Lang "acct.totp_scan"}}</p>
{{if .Sec.QR}}<img class="qr" src="{{.Sec.QR}}" alt="{{t .Lang "acct.totp_qr_alt"}}" width="200" height="200">{{end}}
<p><code>{{.Sec.Secret}}</code></p>
<form method="post" action="/account/totp/enable" class="stack"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input name="code" type="text" inputmode="numeric" autocomplete="one-time-code" maxlength="6" required>
<button class="btn btn-sm" type="submit">{{t .Lang "acct.totp_enable"}}</button>
</form>
{{else}}<form method="post" action="/account/totp/begin"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn btn-sm" type="submit">{{t .Lang "totp_setup_btn"}}</button></form>{{end}}
</article>
{{if .Sec.TGAvail}}<article class="card">
<h2>{{t .Lang "tfa_method_telegram"}}{{if .Sec.TGLinked}} <span class="muted">{{t .Lang "acct.on"}}</span>{{end}}</h2>
{{if .Sec.TGLinked}}<form method="post" action="/account/telegram/unlink" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}
{{if .Sec.TOTPOn}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>{{end}}
<button class="btn btn-sm btn-danger" type="submit">{{t .Lang "acct.tg_unlink"}}</button>
</form>
{{else}}<form method="post" action="/account/telegram/link"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn btn-sm" type="submit">{{t .Lang "acct.tg_link"}}</button></form>{{end}}
</article>{{end}}
<article class="card">
<h2>{{t .Lang "acct.passkeys"}}</h2>
<ul class="rows">{{range .Sec.Passkeys}}<li><div><strong>{{if .Name}}{{.Name}}{{else}}{{t $.Lang "acct.passkey_default"}}{{end}}</strong>
<span class="muted">{{t $.Lang "acct.passkey_added"}} {{.CreatedAt.Format "2006-01-02"}}{{if .LastUsedAt.Valid}} &middot; {{t $.Lang "acct.passkey_last_used"}} {{.LastUsedAt.Time.Format "2006-01-02"}}{{end}}</span>
{{if .Stale}}<span class="muted">{{t $.Lang "acct.passkey_stale"}} {{.Host}}</span>{{end}}</div>
<form method="post" action="/account/passkey/delete"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><button class="btn btn-sm btn-danger" type="submit">{{t $.Lang "acct.passkey_remove"}}</button></form></li>{{else}}<li class="muted">{{t .Lang "acct.passkey_none"}}</li>{{end}}</ul>
<button type="button" id="passkey-add" class="btn btn-sm" data-csrf="{{$.CSRF}}" data-begin="/account/passkey/begin" data-finish="/account/passkey/finish" data-default-name="{{t .Lang "acct.passkey_default"}}" data-msg-cancelled="{{t .Lang "acct.passkey_cancelled"}}" data-msg-error="{{t .Lang "acct.passkey_add_error"}}" data-msg-unsupported="{{t .Lang "acct.passkey_unsupported"}}">{{t .Lang "acct.passkey_add"}}</button>
<p class="notice err" id="passkey-error" role="alert" hidden></p>
</article>
<article class="card">
<h2>{{t .Lang "acct.twofa_title"}}</h2>
<form method="post" action="/account/2fa/prefs" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<label class="check"><input type="checkbox" name="require" value="1"{{if .Sec.Require}} checked{{end}}> {{t .Lang "tfa_require"}}</label>
<label class="check"><input type="checkbox" name="mode" value="all"{{if .Sec.All}} checked{{end}}> {{t .Lang "tfa_mode_all"}}</label>
<p class="muted">{{t .Lang "acct.require_hint"}}</p>
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}
{{if .Sec.TOTPOn}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>{{end}}
<button class="btn btn-sm" type="submit">{{t .Lang "acct.save"}}</button>
</form>
</article>
<article class="card">
<h2>{{t .Lang "acct.sessions"}}</h2>
<ul class="rows">{{range .Sec.Sessions}}<li><div><strong>{{if .Device}}{{.Device}}{{else}}{{t $.Lang "acct.session_unknown_device"}}{{end}}{{if .Current}} <span class="muted">({{t $.Lang "acct.session_current"}})</span>{{end}}</strong>
<span class="muted">{{if .Location}}{{.Location}}{{else}}{{t $.Lang "acct.session_unknown_location"}}{{end}} &middot; {{.StartedAt.Format "2006-01-02 15:04"}}</span></div>
{{if not .Current}}<form method="post" action="/account/session/revoke"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><button class="btn btn-sm btn-danger" type="submit">{{t $.Lang "acct.session_revoke"}}</button></form>{{end}}</li>{{end}}</ul>
<form method="post" action="/account/sessions/revoke-others"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn btn-sm btn-danger" type="submit">{{t .Lang "acct.sessions_revoke_others"}}</button></form>
</article>
</div>
{{uiTabsEnd}}{{else}}{{template "acct_creds" .}}
<article class="card" id="totp">
<h2>{{t .Lang "tfa_method_totp"}}{{if .Sec.TOTPOn}} <span class="muted">{{t .Lang "acct.on"}}</span>{{end}}</h2>
{{if .Sec.TOTPOn}}<p class="muted">{{t .Lang "acct.recovery_left" "N" .Sec.RecoveryLeft}}</p>
<form method="post" action="/account/recovery" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}
<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>
<button class="btn btn-sm btn-secondary" type="submit">{{t .Lang "acct.recovery_btn"}}</button>
</form>
<form method="post" action="/account/totp/disable" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<p class="muted">{{t .Lang "confirm_disable_2fa"}}</p>
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}
<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>
<button class="btn btn-sm btn-danger" type="submit">{{t .Lang "totp_remove_btn"}}</button>
</form>
{{else if .Sec.TOTPSetup}}<p>{{t .Lang "acct.totp_scan"}}</p>
{{if .Sec.QR}}<img class="qr" src="{{.Sec.QR}}" alt="{{t .Lang "acct.totp_qr_alt"}}" width="200" height="200">{{end}}
<p><code>{{.Sec.Secret}}</code></p>
<form method="post" action="/account/totp/enable" class="stack"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input name="code" type="text" inputmode="numeric" autocomplete="one-time-code" maxlength="6" required>
<button class="btn btn-sm" type="submit">{{t .Lang "acct.totp_enable"}}</button>
</form>
{{else}}<form method="post" action="/account/totp/begin"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn btn-sm" type="submit">{{t .Lang "totp_setup_btn"}}</button></form>{{end}}
</article>
{{if .Sec.TGAvail}}<article class="card">
<h2>{{t .Lang "tfa_method_telegram"}}{{if .Sec.TGLinked}} <span class="muted">{{t .Lang "acct.on"}}</span>{{end}}</h2>
{{if .Sec.TGLinked}}<form method="post" action="/account/telegram/unlink" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}
{{if .Sec.TOTPOn}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>{{end}}
<button class="btn btn-sm btn-danger" type="submit">{{t .Lang "acct.tg_unlink"}}</button>
</form>
{{else}}<form method="post" action="/account/telegram/link"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn btn-sm" type="submit">{{t .Lang "acct.tg_link"}}</button></form>{{end}}
</article>{{end}}
<article class="card">
<h2>{{t .Lang "acct.passkeys"}}</h2>
<ul class="rows">{{range .Sec.Passkeys}}<li><div><strong>{{if .Name}}{{.Name}}{{else}}{{t $.Lang "acct.passkey_default"}}{{end}}</strong>
<span class="muted">{{t $.Lang "acct.passkey_added"}} {{.CreatedAt.Format "2006-01-02"}}{{if .LastUsedAt.Valid}} &middot; {{t $.Lang "acct.passkey_last_used"}} {{.LastUsedAt.Time.Format "2006-01-02"}}{{end}}</span>
{{if .Stale}}<span class="muted">{{t $.Lang "acct.passkey_stale"}} {{.Host}}</span>{{end}}</div>
<form method="post" action="/account/passkey/delete"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><button class="btn btn-sm btn-danger" type="submit">{{t $.Lang "acct.passkey_remove"}}</button></form></li>{{else}}<li class="muted">{{t .Lang "acct.passkey_none"}}</li>{{end}}</ul>
<button type="button" id="passkey-add" class="btn btn-sm" data-csrf="{{$.CSRF}}" data-begin="/account/passkey/begin" data-finish="/account/passkey/finish" data-default-name="{{t .Lang "acct.passkey_default"}}" data-msg-cancelled="{{t .Lang "acct.passkey_cancelled"}}" data-msg-error="{{t .Lang "acct.passkey_add_error"}}" data-msg-unsupported="{{t .Lang "acct.passkey_unsupported"}}">{{t .Lang "acct.passkey_add"}}</button>
<p class="notice err" id="passkey-error" role="alert" hidden></p>
</article>
<article class="card">
<h2>{{t .Lang "acct.twofa_title"}}</h2>
<form method="post" action="/account/2fa/prefs" class="stack" data-tfa-confirm="/2fa/confirm"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<label class="check"><input type="checkbox" name="require" value="1"{{if .Sec.Require}} checked{{end}}> {{t .Lang "tfa_require"}}</label>
<label class="check"><input type="checkbox" name="mode" value="all"{{if .Sec.All}} checked{{end}}> {{t .Lang "tfa_mode_all"}}</label>
<p class="muted">{{t .Lang "acct.require_hint"}}</p>
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}
{{if .Sec.TOTPOn}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code"></div>{{end}}
<button class="btn btn-sm" type="submit">{{t .Lang "acct.save"}}</button>
</form>
</article>
<article class="card">
<h2>{{t .Lang "acct.sessions"}}</h2>
<ul class="rows">{{range .Sec.Sessions}}<li><div><strong>{{if .Device}}{{.Device}}{{else}}{{t $.Lang "acct.session_unknown_device"}}{{end}}{{if .Current}} <span class="muted">({{t $.Lang "acct.session_current"}})</span>{{end}}</strong>
<span class="muted">{{if .Location}}{{.Location}}{{else}}{{t $.Lang "acct.session_unknown_location"}}{{end}} &middot; {{.StartedAt.Format "2006-01-02 15:04"}}</span></div>
{{if not .Current}}<form method="post" action="/account/session/revoke"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><button class="btn btn-sm btn-danger" type="submit">{{t $.Lang "acct.session_revoke"}}</button></form>{{end}}</li>{{end}}</ul>
<form method="post" action="/account/sessions/revoke-others"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn btn-sm btn-danger" type="submit">{{t .Lang "acct.sessions_revoke_others"}}</button></form>
</article>
{{end}}
<script src="/static/passkeys/passkey.js" defer></script>
<script src="/static/ui/ui-dialogs.js" defer></script><script src="/static/twofa/confirm.js" defer></script>{{end}}
`
