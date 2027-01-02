package notifykit

import (
	"bytes"
	"html/template"
	"net/http"
	"net/url"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type SettingsOptions struct {
	Prefs PrefsOptions
	// Switches lists the channels that get a master switch. A channel that
	// is off sends nothing except locked events.
	Switches []string
	// SwitchValues holds the stored master switches; a missing channel is on.
	SwitchValues map[string]bool
	// SwitchHints maps a channel to a note shown next to its switch.
	SwitchHints map[string]string
	// TestAction is where a test send posts (channel in field "channel").
	// Empty hides the test buttons.
	TestAction string
	// ShowAdmin adds the staff events table.
	ShowAdmin bool
	// Tools maps a channel to a control shown between its name and its switch,
	// such as GroupLink.
	Tools map[string]template.HTML
	// Extra is product-specific HTML shown below the form in the same card, such
	// as the extra Telegram chat ids. It may hold forms of its own.
	Extra template.HTML
}

const settingsHTML = `<div class="account-grid">
<section class="card">
<h2>{{t "notifykit.settings_title" "Notifications"}}</h2>
<form method="post" action="{{.O.Prefs.Action}}" class="stack al-prefs" data-swap data-auto data-swap-ok="{{t "notifykit.saved" "Saved"}}">{{if .O.Prefs.CSRFName}}<input type="hidden" name="{{.O.Prefs.CSRFName}}" value="{{.O.Prefs.CSRFValue}}">{{end}}
{{if .Switches}}<div class="stack nk-switches">{{range .Switches}}<div class="flex flex-between security-row"><div class="security-row-label"><span>{{.Label}}{{if .Hint}}<br><small class="opacity-70">{{.Hint}}</small>{{end}}</span></div><div class="flex gap-10">{{.Tool}}{{if $.O.TestAction}}<button type="submit" form="nk-test-{{.Channel}}" class="btn btn-sm btn-secondary">{{t "notifykit.test" "Test"}}</button>{{end}}<div class="tswitch"><input type="checkbox" class="tswitch-input" id="nc-{{.Channel}}" name="chan" value="{{.Channel}}"{{if .On}} checked{{end}}><label for="nc-{{.Channel}}" class="tswitch-label"><div class="ball"></div></label></div></div></div>{{end}}</div>{{end}}
{{.Member}}
{{if .Admin}}{{.Admin}}{{end}}
<button type="submit" class="btn btn-primary btn-icon-only" aria-label="{{t "notifykit.save" "Save"}}" title="{{t "notifykit.save" "Save"}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></form>
{{.O.Extra}}
{{if .Tests}}{{range .Tests}}<form id="nk-test-{{.Channel}}" method="post" action="{{$.O.TestAction}}" class="inline-form" data-swap data-swap-ok="{{t "notifykit.test_sent" "Test notification sent."}}">{{if $.O.Prefs.CSRFName}}<input type="hidden" name="{{$.O.Prefs.CSRFName}}" value="{{$.O.Prefs.CSRFValue}}">{{end}}<input type="hidden" name="channel" value="{{.Channel}}"></form>{{end}}{{end}}
</section>
</div>`

type switchView struct {
	Channel, Label, Hint string
	On                   bool
	Tool                 template.HTML
}

// GroupLink is the control that adds the product's Telegram bot to a group,
// which links the group to the account that token names.
func GroupLink(bot, token, label string) template.HTML {
	if bot == "" || token == "" {
		return ""
	}
	e := template.HTMLEscapeString
	href := "https://t.me/" + url.PathEscape(bot) + "?startgroup=" + url.QueryEscape(token)
	return template.HTML(`<a class="btn-icon-only" href="` + e(href) + `" target="_blank" rel="noopener noreferrer" title="` + e(label) + `" aria-label="` + e(label) + `"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-users-gear"></use></svg></a>`)
}

// GroupUnlock takes the place of GroupLink until the person confirmed who they
// are. It sends the page's form with that id.
func GroupUnlock(form, label string) template.HTML {
	e := template.HTMLEscapeString
	return template.HTML(`<button type="submit" class="btn-icon-only" form="` + e(form) + `" name="back" value="notifications" title="` + e(label) + `" aria-label="` + e(label) + `"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-users-gear"></use></svg></button>`)
}

func SettingsTab(o SettingsOptions) template.HTML {
	tr := o.Prefs.tr
	tpl, err := template.New("nk-settings").Funcs(template.FuncMap{
		"t": func(key, fallback string) string { return tr(key, fallback) },
	}).Parse(settingsHTML)
	if err != nil {
		logger.Error("notifykit: settings template is invalid: %v", err)
		return ""
	}
	var switches, tests []switchView
	for _, ch := range o.Switches {
		on := true
		if v, set := o.SwitchValues[ch]; set {
			on = v
		}
		label := tr("notifykit.chan."+ch, ch)
		switches = append(switches, switchView{Channel: ch, Label: label, Hint: o.SwitchHints[ch], On: on, Tool: o.Tools[ch]})
		tests = append(tests, switchView{Channel: ch, Label: tr("notifykit.test", "Send a test") + ": " + label})
	}
	if o.TestAction == "" {
		tests = nil
	}
	member := o.Prefs
	member.NoForm = true
	member.Audience = ""
	data := map[string]any{"O": o, "Switches": switches, "Tests": tests, "Member": PrefsPanel(member)}
	hasAdmin := false
	for _, ev := range o.Prefs.Events {
		if ev.Audience == AudienceAdmin {
			hasAdmin = true
			break
		}
	}
	if o.ShowAdmin && hasAdmin {
		admin := o.Prefs
		admin.NoForm = true
		admin.Audience = AudienceAdmin
		admin.Title = tr("notifykit.admin_events", "Staff notifications")
		data["Admin"] = PrefsPanel(admin)
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		logger.Error("notifykit: settings render failed: %v", err)
		return ""
	}
	return template.HTML(buf.String())
}

// ParseSwitches reads the submitted master switches: every listed channel
// gets an explicit value so switching one off sticks.
func ParseSwitches(r *http.Request, channels []string) map[string]bool {
	if err := r.ParseForm(); err != nil {
		logger.Warn("notifykit: channel switches form not parsed: %v", err)
	}
	on := map[string]bool{}
	for _, v := range r.Form["chan"] {
		on[v] = true
	}
	out := make(map[string]bool, len(channels))
	for _, ch := range channels {
		out[ch] = on[ch]
	}
	return out
}
