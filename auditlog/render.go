package auditlog

import (
	"bytes"
	"html/template"

	"github.com/CarlSinclair/csuit-libs/exportkit"
	"github.com/CarlSinclair/csuit-libs/logger"
)

const pageHTML = `<link rel="stylesheet" href="/static/shared/auditlog.css">
<div class="card">
<form method="get" action="{{.V.Base}}" class="al-filters" data-auditlog-filter>
<div class="flex gap-10 items-center flex-wrap"><div class="form-group"><label for="al-from">{{t "auditlog.from" "From"}}</label><input id="al-from" type="date" name="date_from" value="{{.V.DateFrom}}"></div>
<div class="form-group"><label for="al-to">{{t "auditlog.to" "To"}}</label><input id="al-to" type="date" name="date_to" value="{{.V.DateTo}}"></div></div>
{{if .V.Entities}}<div class="form-group"><label for="al-entity">{{.EntityLabel}}</label><select id="al-entity" name="entity"><option value="">{{t "auditlog.all_records" "All"}}</option>{{range .V.Entities}}<option value="{{.Value}}"{{if eq .Value $.V.Entity}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
{{end}}{{if .V.HasUsers}}<div class="form-group"><label for="al-user">{{t "auditlog.user" "User"}}</label><select id="al-user" name="user_id"><option value="">{{t "auditlog.all_users" "All users"}}</option>{{range .V.Users}}<option value="{{.Value}}"{{if eq .Value $.V.FilterUser}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
{{end}}<div class="form-group"><label for="al-action">{{t "auditlog.action" "Action"}}</label><select id="al-action" name="action"><option value="">{{t "auditlog.all_actions" "All actions"}}</option>{{range .V.Actions}}<option value="{{.Value}}"{{if eq .Value $.V.Filter.Action}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
<div class="form-group"><label for="al-q">{{t "auditlog.search" "Search"}}</label><input id="al-q" type="text" name="q" value="{{.V.Filter.Q}}" maxlength="100"></div>
{{if .V.Only}}<input type="hidden" name="only" value="1">{{end}}
{{if .V.OnlyURL}}<a class="btn {{if .V.Only}}btn-primary{{else}}btn-secondary{{end}}" href="{{.V.OnlyURL}}"{{if .V.Only}} aria-current="true"{{end}}>{{.OnlyLabel}}</a>{{end}}
</form>
</div>
{{if .V.Rows}}<div class="card"><div class="al-head"><span class="opacity-70">{{.V.Total}} {{t "auditlog.entries" "entries"}}</span><a class="btn btn-sm btn-icon-only btn-secondary" href="#modal-audit-export" title="{{t "auditlog.export" "Export"}}" aria-label="{{t "auditlog.export" "Export"}}"><svg class="icon"><use href="{{icon "download"}}"></use></svg></a></div>
<div class="table-container"><table class="table"><thead><tr><th>{{t "auditlog.when" "When"}}</th><th>{{t "auditlog.user" "User"}}</th><th>{{t "auditlog.action" "Action"}}</th>{{if .V.HasLocation}}<th>{{t "auditlog.location" "Location"}}</th>{{end}}<th></th></tr></thead>
<tbody>{{range .V.Rows}}<tr><td><time data-local-time datetime="{{.ISO}}">{{.Fallback}}</time></td><td>{{if .UserLink}}<a href="{{.UserLink}}">{{.User}}</a>{{else}}{{.User}}{{end}}</td><td>{{if .Link}}<a href="{{.Link}}">{{.Action}}</a>{{else}}{{.Action}}{{end}}</td>{{if $.V.HasLocation}}<td>{{.Location}}</td>{{end}}
<td><a class="btn btn-sm btn-icon-only btn-secondary" href="#modal-audit-{{.ID}}" title="{{t "auditlog.details" "Details"}}" aria-label="{{t "auditlog.details" "Details"}}"><svg class="icon"><use href="{{icon "search"}}"></use></svg></a></td></tr>{{end}}</tbody></table></div></div>
{{range .V.Rows}}<div id="modal-audit-{{.ID}}" class="modal"><a href="#" class="modal-close-overlay"></a><div class="modal-content"><a href="#" class="close-x">&times;</a>
<div class="modal-header"><h2>{{.Action}}</h2></div>
<dl class="al-details"><dt>{{t "auditlog.when" "When"}}</dt><dd><time data-local-time datetime="{{.ISO}}">{{.Fallback}}</time></dd><dt>{{t "auditlog.user" "User"}}</dt><dd>{{.User}}</dd>{{if .Location}}<dt>{{t "auditlog.location" "Location"}}</dt><dd>{{.Location}}</dd>{{end}}{{if .Agent}}<dt>{{t "auditlog.device" "Device"}}</dt><dd>{{.Agent}}</dd>{{end}}
{{range .Lines}}<dt>{{.Label}}</dt><dd>{{if .Changed}}{{if .Old}}<del class="al-old">{{.Old}}</del>{{end}}{{if .New}}<ins class="al-new">{{.New}}</ins>{{end}}{{else if .Link}}<a href="{{.Link}}">{{.Value}}</a>{{else}}{{.Value}}{{end}}</dd>{{end}}</dl>
{{if .Buttons}}<div class="al-buttons">{{.Buttons}}</div>{{end}}
</div></div>{{end}}
{{.Export}}
<div class="al-pager">{{if .V.Prev}}<a class="btn btn-sm btn-secondary" href="{{.V.Prev}}">{{t "auditlog.prev" "Previous"}}</a>{{end}}{{if .V.Next}}<a class="btn btn-sm btn-secondary" href="{{.V.Next}}">{{t "auditlog.next" "Next"}}</a>{{end}}</div>
{{else}}<p class="opacity-70">{{t "auditlog.empty" "No activity recorded yet."}}</p>{{end}}
<script src="/static/shared/localtime.js" defer></script>
<script src="/static/shared/auditlog.js" defer></script>`

// Render returns the whole audit page body (filters, table, details modals,
// paging) to embed inside a product's own layout.
func Render(v View, o PageOptions) template.HTML {
	tpl, err := template.New("auditlog").Funcs(template.FuncMap{
		"t": func(key, fallback string) string { return o.tr(key, fallback) },
		"icon": func(name string) string {
			if o.Icon != nil {
				return o.Icon(name)
			}
			return "/static/ui/ui-icons.svg#fa-" + name
		},
	}).Parse(pageHTML)
	if err != nil {
		logger.Error("auditlog: page template is invalid: %v", err)
		return ""
	}
	hidden := []exportkit.Hidden{}
	for _, h := range []exportkit.Hidden{
		{Name: "date_from", Value: v.DateFrom}, {Name: "date_to", Value: v.DateTo}, {Name: "user_id", Value: v.FilterUser},
		{Name: "action", Value: v.Filter.Action}, {Name: "q", Value: v.Filter.Q},
		{Name: "entity", Value: v.Entity}, {Name: "only", Value: map[bool]string{true: "1"}[v.Only]},
	} {
		if h.Value != "" {
			hidden = append(hidden, h)
		}
	}
	export := exportkit.Modal(exportkit.ModalConfig{ID: "modal-audit-export", Action: v.Base, Hidden: hidden}, o.T)
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, map[string]any{"V": v, "Export": export, "EntityLabel": o.EntityLabel, "OnlyLabel": o.OnlyLabel}); err != nil {
		logger.Error("auditlog: page render failed: %v", err)
		return ""
	}
	return template.HTML(buf.String())
}
