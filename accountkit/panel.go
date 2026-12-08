package accountkit

import (
	"bytes"
	"html/template"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/uikit"
)

// PanelOptions shapes the shared danger-zone card for products whose pages use
// the standard card, button and modal classes.
type PanelOptions struct {
	// T returns the translation of a key, or the key or "" when unknown.
	T func(key string) string
	// Icon returns the sprite href of an icon name ("trash").
	Icon func(name string) string
	// Prefix is where the handlers are mounted ("/account").
	Prefix string
	// Subject says what the person types when they have no password
	// ("email address" wording comes from locale key accountkit.confirm_label).
	Subject Subject
	// NeedsCode shows a 2FA code field on the delete and deactivate forms.
	NeedsCode bool
	// NoSecondFactor says the person has no second factor, so the delete form
	// skips the 2FA step and deletes on the password or typed word alone.
	NoSecondFactor bool
	// NoSessions drops the sign-out-everywhere row for pages whose sessions card already has it.
	NoSessions bool
	// HasDeactivate shows the step-away row.
	HasDeactivate bool
	// CSRF is a hidden token name/value pair, when the product uses one.
	CSRFName, CSRFValue string
	// Include lists extra things the export and delete modals can include, one
	// switch each (CSuit lists the connected apps). Every switch is on by
	// default and is sent as Name=1 when on.
	Include []Include
}

// Include is one switch in the export and delete modals.
type Include struct {
	Name  string
	Label string
}

func (o PanelOptions) tr(key, fallback string) string {
	if o.T == nil {
		return fallback
	}
	v := o.T(key)
	if v == "" || v == key {
		return fallback
	}
	return v
}

const modalsHTML = `{{define "deactivate"}}<p>{{t "accountkit.deactivate_warning" "You will be signed out everywhere. Sign in again to come back."}}</p>
<form method="post" action="{{.P}}/deactivate" class="stack">{{template "proof" (dict "O" .O "ID" "dea" "T" .T "Code" true)}}
<div class="modal-footer"><a href="#" class="btn btn-icon-only btn-secondary" aria-label="{{t "accountkit.cancel" "Cancel"}}" title="{{t "accountkit.cancel" "Cancel"}}"><svg class="icon" aria-hidden="true"><use href="{{icon "x"}}"></use></svg></a><button type="submit" class="btn btn-icon-only btn-danger" aria-label="{{t "accountkit.deactivate" "Deactivate my account"}}" title="{{t "accountkit.deactivate" "Deactivate my account"}}"><svg class="icon" aria-hidden="true"><use href="{{icon "pause"}}"></use></svg></button></div></form>{{end}}
{{define "delete"}}<p>{{t "accountkit.delete_warning" "Your account and access are removed for good."}}</p>
<p><a href="{{.P}}/export" download class="btn btn-icon-only btn-secondary" aria-label="{{t "accountkit.export" "Download my data"}}" title="{{t "accountkit.export" "Download my data"}}"><svg class="icon" aria-hidden="true"><use href="{{icon "download"}}"></use></svg></a></p>
<form method="post" action="{{.P}}/delete" class="stack"{{if not .O.NoSecondFactor}} data-tfa-confirm{{end}}>{{template "include" (dict "O" .O "ID" "del")}}{{template "proof" (dict "O" .O "ID" "del" "T" .T "Word" "DELETE" "Code" false)}}
<div class="modal-footer"><a href="#" class="btn btn-icon-only btn-secondary" aria-label="{{t "accountkit.cancel" "Cancel"}}" title="{{t "accountkit.cancel" "Cancel"}}"><svg class="icon" aria-hidden="true"><use href="{{icon "x"}}"></use></svg></a><button type="submit" class="btn btn-icon-only btn-danger" aria-label="{{t "accountkit.delete" "Delete my account"}}" title="{{t "accountkit.delete" "Delete my account"}}"><svg class="icon" aria-hidden="true"><use href="{{icon "trash"}}"></use></svg></button></div></form>{{end}}
{{define "logout"}}<form method="post" action="{{.P}}/logout-all" class="inline-form" data-confirm="{{t "accountkit.sessions_confirm" "Sign out of all other devices?"}}">{{if .O.CSRFName}}<input type="hidden" name="{{.O.CSRFName}}" value="{{.O.CSRFValue}}">{{end}}{{.Button}}</form>{{end}}`

const includeHTML = `{{define "include"}}{{range $i, $c := .O.Include}}<div class="form-group"><div class="flex items-center gap-10"><div class="tswitch"><input type="checkbox" class="tswitch-input" id="{{$.ID}}-i{{$i}}" name="{{$c.Name}}" value="1" checked><label for="{{$.ID}}-i{{$i}}" class="tswitch-label"><div class="ball"></div></label></div><label for="{{$.ID}}-i{{$i}}">{{$c.Label}}</label></div></div>{{end}}{{end}}`

const proofHTML = `{{define "proof"}}{{if .O.CSRFName}}<input type="hidden" name="{{.O.CSRFName}}" value="{{.O.CSRFValue}}">{{end}}{{if .O.Subject.HasPassword}}<div class="form-group"><label for="{{.ID}}-pw">{{call .T "accountkit.password" "Current password"}}</label><input id="{{.ID}}-pw" name="password" type="password" autocomplete="current-password" required></div>{{else}}<div class="form-group">{{if .Word}}<label for="{{.ID}}-confirm">{{call .T "accountkit.confirm_word" "Type DELETE to confirm"}}</label><input id="{{.ID}}-confirm" name="confirm" type="text" autocomplete="off" placeholder="{{.Word}}" required>{{else}}<label for="{{.ID}}-confirm">{{call .T "accountkit.confirm_label" "Type your email address to confirm"}}</label><input id="{{.ID}}-confirm" name="confirm" type="text" autocomplete="off" placeholder="{{.O.Subject.Label}}" required>{{end}}</div>{{end}}{{if and .Code .O.NeedsCode}}<div class="form-group"><label for="{{.ID}}-code">{{call .T "accountkit.code" "Authentication code"}}</label><input id="{{.ID}}-code" name="totp_code" type="text" autocomplete="one-time-code"></div>{{end}}{{end}}`

// Panel renders the danger-zone card and its modals through the uikit
// builders. The returned HTML belongs on the account page, on its security
// (or account) tab.
func Panel(o PanelOptions) template.HTML {
	if o.Prefix == "" {
		o.Prefix = "/account"
	}
	t := func(key, fallback string) string { return o.tr(key, fallback) }
	icon := func(name string) string {
		if o.Icon != nil {
			return o.Icon(name)
		}
		return "/static/ui/ui-icons.svg#fa-" + name
	}
	tpl, err := template.New("accountkit").Funcs(template.FuncMap{
		"t":    t,
		"icon": icon,
		"dict": func(kv ...any) map[string]any {
			m := map[string]any{}
			for i := 0; i+1 < len(kv); i += 2 {
				m[kv[i].(string)] = kv[i+1]
			}
			return m
		},
	}).Parse(includeHTML + proofHTML + modalsHTML)
	if err != nil {
		logger.Error("accountkit: panel template is invalid: %v", err)
		return ""
	}
	render := func(name string, extra map[string]any) template.HTML {
		var buf bytes.Buffer
		data := map[string]any{"O": o, "P": o.Prefix, "T": t}
		for k, v := range extra {
			data[k] = v
		}
		if err := tpl.ExecuteTemplate(&buf, name, data); err != nil {
			logger.Error("accountkit: panel part %s failed to render: %v", name, err)
			return ""
		}
		return template.HTML(buf.String())
	}
	rows := []uikit.DangerRow{
		{Icon: icon("download"), Title: t("accountkit.export", "Download my data"), Hint: t("accountkit.export_hint", "A JSON file with everything we hold about you."), Href: "#accountExportModal"},
	}
	if !o.NoSessions {
		rows = append(rows, uikit.DangerRow{Icon: icon("logout"), Title: t("accountkit.sessions", "Sign out everywhere"), Hint: t("accountkit.sessions_hint", "Ends every other session on every device."), Action: render("logout", map[string]any{"Button": uikit.DangerTextButton(t("accountkit.sessions", "Sign out everywhere"))})})
	}
	if o.HasDeactivate {
		rows = append(rows, uikit.DangerRow{Icon: icon("pause"), Title: t("accountkit.deactivate", "Deactivate my account"), Hint: t("accountkit.deactivate_hint", "Reversible. Signing in again reactivates it."), Href: "#modal-deactivate-account"})
	}
	rows = append(rows, uikit.DangerRow{Icon: icon("trash"), Title: t("accountkit.delete", "Delete my account"), Hint: t("accountkit.delete_hint", "Permanent. This cannot be undone."), Href: "#modal-delete-account", Danger: true})
	var out bytes.Buffer
	out.WriteString(string(uikit.RenderDanger(uikit.DangerCard{Title: t("accountkit.title", "Danger zone"), Rows: rows})))
	out.WriteString(string(ExportModal(o)))
	if o.HasDeactivate {
		out.WriteString(string(uikit.RenderModal(uikit.ModalData{ID: "modal-deactivate-account", Title: t("accountkit.deactivate", "Deactivate my account"), Body: render("deactivate", nil)})))
	}
	out.WriteString(string(uikit.RenderModal(uikit.ModalData{ID: "modal-delete-account", Title: t("accountkit.delete", "Delete my account"), Body: render("delete", nil)})))
	return template.HTML(out.String())
}
