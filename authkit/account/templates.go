package account

import (
	"html/template"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type SecurityView struct {
	Lang    string
	CSRF    string
	Sec     Security
	Profile template.HTML
	Danger  template.HTML
	Notif   template.HTML
	// Forms replaces the attributes that say where a form of the page goes, by the
	// name of the form, for a product whose routes are not the ones of Kit.
	Forms map[string]template.HTMLAttr
}

// Form is where the form of that name goes.
func (v SecurityView) Form(name string) template.HTMLAttr {
	if own, ok := v.Forms[name]; ok {
		return own
	}
	const post, confirm = `method="post" action="/account/`, `" data-tfa-confirm="/2fa/confirm"`
	// Connecting a method asks for a proof only when the account has one.
	connect := template.HTMLAttr(`"`)
	if v.Sec.HasFactor() {
		connect = confirm
	}
	switch name {
	case "passkey-add":
		return `data-begin="/account/passkey/begin" data-finish="/account/passkey/finish"`
	case "password", "email", "recovery":
		return template.HTMLAttr(post + name + confirm)
	case "telegram-unlink":
		return post + `telegram/unlink` + confirm
	case "totp-disable":
		return post + `totp/disable` + confirm
	case "prefs":
		return post + `2fa/prefs` + confirm
	case "telegram-link":
		return post + `telegram/link` + connect
	case "passkey-delete":
		return post + `passkey/delete` + confirm
	case "session-revoke":
		return post + `session/revoke"`
	case "sessions-others":
		return post + `sessions/revoke-others"`
	case "totp-begin":
		return post + `totp/begin"`
	case "totp-enable":
		return post + `totp/enable` + connect
	}
	logger.Error("account: the account page has no form named %q", name)
	return ""
}

func (v SecurityView) TelegramLabel(connected, label string) template.HTML {
	return TelegramLabel(v.Sec.TGLinked, v.Sec.TGPhoto, v.Sec.TGUsername, connected, label)
}

// TelegramLabel is the Telegram row of an account page: the icon, and once an
// account is linked its picture, that it is connected, and its name.
func TelegramLabel(linked bool, photo, username, connected, label string) template.HTML {
	e := template.HTMLEscapeString
	out := `<svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-telegram"></use></svg>`
	if !linked {
		return template.HTML(out + `<span>` + e(label) + `</span>`)
	}
	if photo != "" {
		out += `<img class="telegram-avatar" src="` + e(photo) + `" alt="">`
	}
	out += `<span class="badge badge-paid">` + e(connected) + `</span>`
	if name := strings.TrimPrefix(strings.TrimSpace(username), "@"); name != "" {
		out += `<span class="opacity-70 telegram-name">@` + e(name) + `</span>`
	}
	return template.HTML(out)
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
{{define "acct_tabs"}}{{if .Notif}}{{$t := uiTabs "acct" "account"}}{{$t = uiTabAdd $t "account" (t .Lang "acct.tab_account") ""}}{{$t = uiTabAdd $t "notifications" (t .Lang "acct.tab_notifications") ""}}{{uiTabsStart $t}}<section class="account-page">{{template "acct_security" .}}</section><section class="account-page">{{.Notif}}</section>{{uiTabsEnd}}{{else}}<div class="account-page">{{template "acct_security" .}}</div>{{end}}{{end}}
{{define "acct_security"}}<span id="dlg-i18n" hidden data-i18n-dlg-confirm-title="{{t .Lang "acct.dlg_confirm_title"}}" data-i18n-dlg-confirm-button="{{t .Lang "acct.dlg_confirm_button"}}" data-i18n-dlg-cancel="{{t .Lang "acct.cancel"}}" data-i18n-dlg-ok="{{t .Lang "acct.dlg_ok"}}" data-i18n-dlg-alert-title="{{t .Lang "acct.dlg_alert_title"}}"></span>{{.Profile}}
<div class="card" id="twofa-card">
<h2>{{t .Lang "acct.security"}}</h2>
<div class="flex flex-between security-row"><div class="security-row-label"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-lock"></use></svg><span>{{t .Lang "acct.password_title"}}</span></div><a href="#modal-password" class="btn-icon-only" title="{{t .Lang "acct.password_title"}}" aria-label="{{t .Lang "acct.password_title"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-edit"></use></svg></a></div>
<hr class="mv-20">
<div class="flex flex-between security-row"><div class="security-row-label"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-envelope"></use></svg><span>{{if .Sec.Email}}{{.Sec.Email}}{{else}}{{t .Lang "acct.email"}}{{end}}</span></div><a href="#modal-email" class="btn-icon-only" title="{{t .Lang "acct.email"}}" aria-label="{{t .Lang "acct.email"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-edit"></use></svg></a></div>
<hr class="mv-20">
<div class="flex flex-between security-row"><div class="security-row-label"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-user-shield"></use></svg><span class="badge {{if eq .Sec.Count 4}}badge-paid{{else if gt .Sec.Count 1}}badge-pending{{else}}badge-failed{{end}}">{{.Sec.Count}}/4</span><span>{{t .Lang "acct.twofa_title"}}</span></div><a href="#modal-2fa" class="btn-icon-only" title="{{t .Lang "acct.twofa_title"}}" aria-label="{{t .Lang "acct.twofa_title"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-edit"></use></svg></a></div>
{{if .Sec.TGAvail}}<hr class="mv-20">
<div class="flex flex-between security-row"><div class="security-row-label">{{.TelegramLabel (t .Lang "acct.tg_connected") (t .Lang "tfa_method_telegram")}}</div>
{{if .Sec.TGLinked}}<form {{$.Form "telegram-unlink"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn-icon-only icon-danger" type="submit" aria-label="{{t .Lang "acct.tg_unlink"}}" title="{{t .Lang "acct.tg_unlink"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></button></form>{{else}}<form {{$.Form "telegram-link"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn-icon-only" type="submit" aria-label="{{t .Lang "acct.tg_link"}}" title="{{t .Lang "acct.tg_link"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-plus"></use></svg></button></form>{{end}}</div>{{end}}
</div>
<div class="card" id="passkeys-card">
<div class="card-title-row"><h2>{{t .Lang "acct.passkeys"}}</h2>
<button type="button" class="btn-icon-only" id="passkey-add" data-csrf="{{.CSRF}}" {{.Form "passkey-add"}} data-default-name="{{t .Lang "acct.passkey_default"}}" data-msg-name="{{t .Lang "acct.passkey_name"}}" data-msg-save="{{t .Lang "acct.save"}}" data-msg-cancelled="{{t .Lang "acct.passkey_cancelled"}}" data-msg-error="{{t .Lang "acct.passkey_add_error"}}" data-msg-unsupported="{{t .Lang "acct.passkey_unsupported"}}" title="{{t .Lang "acct.passkey_add"}}" aria-label="{{t .Lang "acct.passkey_add"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-plus"></use></svg></button></div>
<ul class="auth-list">{{range .Sec.Passkeys}}<li class="auth-list-item"><div class="auth-list-main"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-key"></use></svg><div><div>{{if .Name}}{{.Name}}{{else}}{{t $.Lang "acct.passkey_default"}}{{end}}</div>
<div class="opacity-70 text-sm">{{t $.Lang "acct.passkey_added"}} {{.CreatedAt.Format "2006-01-02"}}{{if .LastUsedAt.Valid}} &middot; {{t $.Lang "acct.passkey_last_used"}} {{.LastUsedAt.Time.Format "2006-01-02"}}{{end}}</div>
{{if .Stale}}<div class="opacity-70 text-sm">{{t $.Lang "acct.passkey_stale"}} {{.Host}}</div>{{end}}</div></div>
<form {{$.Form "passkey-delete"}} class="auth-list-form"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="btn-icon-only icon-danger" title="{{t $.Lang "acct.passkey_remove"}}" aria-label="{{t $.Lang "acct.passkey_remove"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></button></form></li>{{else}}<li class="opacity-70">{{t .Lang "acct.passkey_none"}}</li>{{end}}</ul>
<p class="text-error" id="passkey-error" role="alert" hidden></p>
</div>
<div class="card" id="sessions-card">
<div class="card-title-row"><h2>{{t .Lang "acct.sessions"}}</h2>
<form {{$.Form "sessions-others"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn btn-sm btn-secondary" type="submit">{{t .Lang "acct.sessions_revoke_others"}}</button></form></div>
<ul class="auth-list">{{range .Sec.Sessions}}<li class="auth-list-item"><div class="auth-list-main"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-laptop"></use></svg><div><div>{{if .Device}}{{.Device}}{{else}}{{t $.Lang "acct.session_unknown_device"}}{{end}}{{if .Current}} <span class="badge badge-success">{{t $.Lang "acct.session_current"}}</span>{{end}}</div>
<div class="opacity-70 text-sm">{{if .Location}}{{.Location}}{{else}}{{t $.Lang "acct.session_unknown_location"}}{{end}} &middot; {{.StartedAt.Format "2006-01-02 15:04"}}</div></div></div>
{{if not .Current}}<form {{$.Form "session-revoke"}} class="auth-list-form"><input type="hidden" name="csrf_token" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="btn-icon-only icon-danger" title="{{t $.Lang "acct.session_revoke"}}" aria-label="{{t $.Lang "acct.session_revoke"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></button></form>{{end}}</li>{{end}}</ul>
</div>
{{.Danger}}
<div id="modal-password" class="modal"><a href="#" class="modal-close-overlay"></a><div class="modal-content modal-auth"><a href="#" class="close-x">&times;</a><div class="modal-header"><h2>{{t .Lang "acct.password_title"}}</h2></div>
{{if not .Sec.HasPassword}}<p class="muted">{{t .Lang "tfa_no_password_warning"}}</p>{{end}}<form {{$.Form "password"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}">
{{if .Sec.TOTPOn}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code" required></div>{{end}}<div class="form-group"><label>{{t .Lang "acct.password_new"}}</label><div class="input-group"><svg class="field-icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-lock"></use></svg><input name="new_password" type="password" autocomplete="new-password" minlength="10" maxlength="72" required></div></div><div class="form-group"><label>{{t .Lang "acct.password_repeat"}}</label><div class="input-group"><svg class="field-icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-lock"></use></svg><input name="new_password2" type="password" autocomplete="new-password" minlength="10" maxlength="72" required></div></div>
<div class="modal-footer"><a href="#" class="btn btn-icon-only btn-secondary" aria-label="{{t .Lang "acct.cancel"}}" title="{{t .Lang "acct.cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button class="btn-icon-only" type="submit" aria-label="{{t .Lang "acct.password_save"}}" title="{{t .Lang "acct.password_save"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div></form>
</div></div>
<div id="modal-email" class="modal"><a href="#" class="modal-close-overlay"></a><div class="modal-content modal-auth"><a href="#" class="close-x">&times;</a><div class="modal-header"><h2>{{t .Lang "acct.email"}}</h2></div>
<form {{$.Form "email"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<div class="form-group"><label>{{t .Lang "acct.email_new"}}</label><div class="input-group"><svg class="field-icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-envelope"></use></svg><input name="email" type="email" maxlength="254" autocomplete="email" value="{{.Sec.Email}}" required></div></div>{{if .Sec.TOTPOn}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code" required></div>{{end}}<p class="muted">{{t .Lang "acct.email_hint"}}</p>
<div class="modal-footer"><a href="#" class="btn btn-icon-only btn-secondary" aria-label="{{t .Lang "acct.cancel"}}" title="{{t .Lang "acct.cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button class="btn-icon-only" type="submit" aria-label="{{t .Lang "acct.email_send"}}" title="{{t .Lang "acct.email_send"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div></form>
</div></div>
<div id="modal-2fa" class="modal"><a href="#" class="modal-close-overlay"></a><div class="modal-content modal-auth"><a href="#" class="close-x">&times;</a><div class="modal-header"><h2>{{t .Lang "acct.twofa_title"}} <span class="badge {{if eq .Sec.Count 4}}badge-paid{{else if gt .Sec.Count 1}}badge-pending{{else}}badge-failed{{end}}">{{.Sec.Count}}/4</span></h2></div>
<div class="flex flex-between security-row"><div class="security-row-label">{{if .Sec.Email}}<svg class="icon text-success" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check-circle"></use></svg>{{end}}<span>{{t .Lang "tfa_method_email"}}</span></div></div>
{{if .Sec.TGAvail}}<div class="flex flex-between security-row"><div class="security-row-label">{{if .Sec.TGLinked}}<svg class="icon text-success" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check-circle"></use></svg>{{end}}<span>{{t .Lang "tfa_method_telegram"}}</span></div>
{{if .Sec.TGLinked}}<form {{$.Form "telegram-unlink"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn-icon-only icon-danger" type="submit" aria-label="{{t .Lang "acct.tg_unlink"}}" title="{{t .Lang "acct.tg_unlink"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></button></form>{{else}}<form {{$.Form "telegram-link"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn btn-success" type="submit">{{t .Lang "tfa_connect_btn"}}</button></form>{{end}}</div>{{end}}
<div class="flex flex-between security-row"><div class="security-row-label">{{if .Sec.Passkeys}}<svg class="icon text-success" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check-circle"></use></svg>{{end}}<span>{{t .Lang "tfa_method_passkey"}}</span></div>{{if not .Sec.Passkeys}}<a href="#passkeys-card" class="btn btn-success" aria-label="{{t .Lang "tfa_add_passkey_btn"}}" title="{{t .Lang "tfa_add_passkey_btn"}}">{{t .Lang "tfa_add_passkey_btn"}}</a>{{end}}</div>
<div class="flex flex-between security-row"><div class="security-row-label">{{if .Sec.TOTPOn}}<svg class="icon text-success" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check-circle"></use></svg>{{end}}<span>{{t .Lang "tfa_method_totp"}}</span></div>
{{if .Sec.TOTPOn}}<a href="#modal-disable-2fa" class="btn btn-danger" aria-label="{{t .Lang "totp_remove_btn"}}" title="{{t .Lang "totp_remove_btn"}}">{{t .Lang "totp_remove_btn"}}</a>{{else if .Sec.TOTPSetup}}<a href="#modal-totp-setup" class="btn btn-success" aria-label="{{t .Lang "totp_setup_btn"}}" title="{{t .Lang "totp_setup_btn"}}">{{t .Lang "totp_setup_btn"}}</a>{{else}}<form {{$.Form "totp-begin"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button class="btn btn-success" type="submit">{{t .Lang "totp_setup_btn"}}</button></form>{{end}}</div>
{{if .Sec.TOTPOn}}<div class="flex flex-between security-row"><div class="security-row-label"><span>{{t .Lang "acct.recovery_left" "N" .Sec.RecoveryLeft}}</span></div><a href="#modal-recovery" class="btn " title="{{t .Lang "acct.recovery_btn"}}" aria-label="{{t .Lang "acct.recovery_btn"}}">{{t .Lang "acct.recovery_btn"}}</a>
</div>{{end}}
<form {{$.Form "prefs"}} class="mt-10"><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<div class="form-group"><div class="flex items-center gap-10"><span class="tswitch"><input type="checkbox" class="tswitch-input" id="tfa-require" name="require" value="1"{{if .Sec.Require}} checked{{end}}><label for="tfa-require" class="tswitch-label"><span class="ball"></span></label></span><label for="tfa-require">{{t .Lang "tfa_require"}}</label></div></div>
<div class="form-group"><div class="flex items-center gap-10"><span class="tswitch"><input type="checkbox" class="tswitch-input" id="tfa-mode" name="mode" value="all"{{if .Sec.All}} checked{{end}}><label for="tfa-mode" class="tswitch-label"><span class="ball"></span></label></span><label for="tfa-mode">{{t .Lang "tfa_mode_all"}}</label></div></div>
<p class="muted">{{t .Lang "acct.require_hint"}}</p>
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}{{if .Sec.TOTPOn}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code" required></div>{{end}}
<div class="form-actions"><button class="btn-icon-only" type="submit" aria-label="{{t .Lang "acct.save"}}" title="{{t .Lang "acct.save"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div></form>
</div></div>
{{if .Sec.TOTPSetup}}<div id="modal-totp-setup" class="modal"><a href="#" class="modal-close-overlay"></a><div class="modal-content modal-auth"><a href="#" class="close-x">&times;</a><div class="modal-header"><h2>{{t .Lang "totp_setup_btn"}}</h2></div>
<p>{{t .Lang "acct.totp_scan"}}</p>
{{if .Sec.QR}}<div class="qr-container"><img class="qr-img" src="{{.Sec.QR}}" alt="{{t .Lang "acct.totp_qr_alt"}}" width="200" height="200"><p class="mt-10"><code>{{.Sec.Secret}}</code></p></div>{{end}}
<form {{$.Form "totp-enable"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}"><div class="flex items-center gap-10"><input class="otp-input" name="code" type="text" inputmode="numeric" autocomplete="one-time-code" maxlength="6" required aria-label="{{t .Lang "tfa_code"}}"><button class="btn-icon-only" type="submit" aria-label="{{t .Lang "acct.totp_enable"}}" title="{{t .Lang "acct.totp_enable"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div></form></div></div>{{end}}
<div id="modal-disable-2fa" class="modal"><a href="#" class="modal-close-overlay"></a><div class="modal-content modal-auth"><a href="#" class="close-x">&times;</a><div class="modal-header"><h2>{{t .Lang "totp_remove_btn"}}</h2></div>
<form {{$.Form "totp-disable"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}">
<p>{{t .Lang "confirm_disable_2fa"}}</p>{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code" required></div>
<div class="modal-footer"><a href="#" class="btn btn-icon-only btn-secondary" aria-label="{{t .Lang "acct.cancel"}}" title="{{t .Lang "acct.cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button class="btn btn-danger" type="submit" aria-label="{{t .Lang "totp_remove_btn"}}" title="{{t .Lang "totp_remove_btn"}}">{{t .Lang "totp_remove_btn"}}</button></div></form>
</div></div>
<div id="modal-recovery" class="modal"><a href="#" class="modal-close-overlay"></a><div class="modal-content modal-auth"><a href="#" class="close-x">&times;</a><div class="modal-header"><h2>{{t .Lang "acct.recovery_btn"}}</h2></div>
<form {{$.Form "recovery"}}><input type="hidden" name="csrf_token" value="{{.CSRF}}">
{{if .Sec.HasPassword}}<div class="form-group"><label>{{t .Lang "acct.password_current"}}</label><input name="password" type="password" autocomplete="current-password" required></div>{{end}}<div class="form-group"><label>{{t .Lang "tfa_code"}}</label><input name="totp_code" type="text" autocomplete="one-time-code" required></div>
<div class="modal-footer"><a href="#" class="btn btn-icon-only btn-secondary" aria-label="{{t .Lang "acct.cancel"}}" title="{{t .Lang "acct.cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button class="btn" type="submit" aria-label="{{t .Lang "acct.recovery_btn"}}" title="{{t .Lang "acct.recovery_btn"}}">{{t .Lang "acct.recovery_btn"}}</button></div></form>
</div></div>
<script src="/static/passkeys/passkey.js" defer></script>
<script src="/static/ui/ui-dialogs.js" defer></script><script src="/static/twofa/confirm.js" defer></script>{{end}}
`
