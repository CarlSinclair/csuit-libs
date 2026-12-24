package uikit

import "html/template"

type StatusFilterItem struct {
	Value   string
	Label   string
	Checked bool
}

const statusFilterTemplate = `{{define "status_filter"}}<div class="seg-toggle">{{range .}}<label><input type="checkbox" name="status" value="{{.Value}}"{{if .Checked}} checked{{end}}><span>{{.Label}}</span></label>{{end}}</div>{{end}}`

func init() {
	template.Must(dangerTmpl.Parse(statusFilterTemplate))
}

func RenderStatusFilter(items []StatusFilterItem) template.HTML {
	return renderPart("status_filter", items)
}
