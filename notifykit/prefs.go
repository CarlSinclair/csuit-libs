package notifykit

import (
	"bytes"
	"html/template"
	"net/http"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// PrefsOptions shapes the channel preferences card.
type PrefsOptions struct {
	T func(key string) string
	// Action is where the form posts ("/account/notifications").
	Action string
	// Channels are the channels this product and this person can use, in
	// order; a channel that is missing (Telegram not linked) is not shown.
	Channels []string
	Events   []EventDef
	// Values holds the person's stored choices ("category/channel").
	Values map[string]bool
	// Hints maps a channel to a short note shown under its column (for
	// example "link Telegram first").
	Hints               map[string]string
	CSRFName, CSRFValue string
	// Audience selects which events the table lists: "" for member events,
	// AudienceAdmin for staff events.
	Audience string
	// LabelPrefix is prepended to a category name to find its label key in T
	// (a product with "notif_cat_" looks up "notif_cat_orders"). Empty shows
	// the bare category name.
	LabelPrefix string
	// Title is an optional heading above the table.
	Title string
	// NoForm renders the table without its own form and save button, for a
	// page that wraps several tables in one form.
	NoForm bool
}

func (o PrefsOptions) tr(key, fallback string) string {
	if o.T == nil {
		return fallback
	}
	v := o.T(key)
	if v == "" || v == key {
		return fallback
	}
	return v
}

type prefRow struct {
	Category string
	Label    string
	Cells    []prefCell
}

type prefCell struct {
	Key     string
	Checked bool
	Locked  bool
}

// Matrix builds the rows of the preferences card: one per category that has
// at least one event, with one switch per channel.
func (o PrefsOptions) Matrix() []prefRow {
	var rows []prefRow
	idx := map[string]int{}
	for _, ev := range o.Events {
		if ev.Audience != o.Audience || ev.Hidden {
			continue
		}
		rowKey := ev.Category
		label := o.tr(o.LabelPrefix+ev.Category, ev.Category)
		if ev.Key != "" {
			rowKey = ev.Key
			label = o.tr(ev.Label, ev.Key)
		}
		i, ok := idx[rowKey]
		if !ok {
			idx[rowKey] = len(rows)
			rows = append(rows, prefRow{Category: rowKey, Label: label, Cells: make([]prefCell, len(o.Channels))})
			i = len(rows) - 1
		}
		for c, ch := range o.Channels {
			cell := &rows[i].Cells[c]
			cell.Key = ev.PrefCategory() + "/" + ch
			if contains(ev.Locked, ch) {
				cell.Locked, cell.Checked = true, true
				continue
			}
			if cell.Locked {
				continue
			}
			if v, set := o.Values[cell.Key]; set {
				cell.Checked = v
			} else if contains(ev.Defaults, ch) {
				cell.Checked = true
			}
		}
	}
	return rows
}

const prefsTable = `{{define "table"}}{{if .O.Title}}<h3>{{.O.Title}}</h3>{{end}}<div class="table-container"><table class="table nk-prefs"><thead><tr><th>{{t "notifykit.event" "Notification"}}</th>{{range .O.Channels}}<th>{{ch .}}</th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr><td>{{.Label}}</td>{{range .Cells}}<td><div class="tswitch"><input type="checkbox" class="tswitch-input" id="np-{{.Key}}" name="pref" value="{{.Key}}"{{if .Checked}} checked{{end}}{{if .Locked}} disabled{{end}}><label for="np-{{.Key}}" class="tswitch-label"><div class="ball"></div></label></div></td>{{end}}</tr>{{end}}</tbody></table></div>
{{range .O.Channels}}{{with index $.O.Hints .}}<p class="opacity-70 text-sm">{{.}}</p>{{end}}{{end}}{{end}}`

const prefsHTML = `{{if .O.NoForm}}{{template "table" .}}{{else}}<form method="post" action="{{.O.Action}}" class="stack al-prefs" data-swap data-auto data-swap-ok="{{t "notifykit.saved" "Saved"}}">{{if .O.CSRFName}}<input type="hidden" name="{{.O.CSRFName}}" value="{{.O.CSRFValue}}">{{end}}
{{template "table" .}}
<button type="submit" class="btn btn-primary btn-icon-only" aria-label="{{t "notifykit.save" "Save"}}" title="{{t "notifykit.save" "Save"}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></form>{{end}}`

// PrefsPanel renders the events-by-channels preferences card.
func PrefsPanel(o PrefsOptions) template.HTML {
	tpl, err := template.New("prefs").Funcs(template.FuncMap{
		"t":  func(key, fallback string) string { return o.tr(key, fallback) },
		"ch": func(c any) string { return o.tr("notifykit.chan."+c.(string), c.(string)) },
	}).Parse(prefsTable + `{{define "x"}}` + prefsHTML + `{{end}}`)
	if err != nil {
		logger.Error("notifykit: preferences template is invalid: %v", err)
		return ""
	}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "x", map[string]any{"O": o, "Rows": o.Matrix()}); err != nil {
		logger.Error("notifykit: preferences render failed: %v", err)
		return ""
	}
	return template.HTML(buf.String())
}

// ParsePrefs reads the submitted switches. Every category/channel pair the
// panel showed gets an explicit value, so unchecking sticks.
func ParsePrefs(r *http.Request, events []EventDef, channels []string) map[string]bool {
	if err := r.ParseForm(); err != nil {
		logger.Warn("notifykit: preferences form not parsed: %v", err)
	}
	on := map[string]bool{}
	for _, v := range r.Form["pref"] {
		on[v] = true
	}
	out := map[string]bool{}
	for _, ev := range events {
		for _, ch := range channels {
			if contains(ev.Locked, ch) {
				continue
			}
			key := ev.PrefCategory() + "/" + ch
			out[key] = on[key]
		}
	}
	return out
}
