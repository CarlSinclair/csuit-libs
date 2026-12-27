package exportkit

import (
	"bytes"
	"html/template"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type Opt struct {
	Value string
	Label string
}

type Choice struct {
	Name     string
	Label    string
	Options  []Opt
	Selected string
	// Select forces a dropdown. By default a choice of up to three options is a rounded segmented radio toggle.
	Select bool
}

type Toggle struct {
	Name    string
	Label   string
	Checked bool
	// SendZero adds a hidden "0" before the checkbox so an unticked toggle still submits the parameter.
	SendZero bool
}

type Hidden struct {
	Name  string
	Value string
}

// Link leads from an export to another one, such as the file of the tax documents.
type Link struct {
	Href  string
	Label string
}

type DateRange struct {
	From string
	To   string
	// FromName and ToName default to "from" and "to".
	FromName string
	ToName   string
	Required bool
}

type ModalConfig struct {
	ID      string
	Action  string
	Title   string
	Help    string
	Submit  string
	Formats []Format
	Hidden  []Hidden
	Choices []Choice
	Toggles []Toggle
	Dates   *DateRange
	Links   []Link
}

const modalHTML = `<div id="{{.ID}}" class="modal">
<a href="#" class="modal-close-overlay" aria-label="{{.Close}}"></a>
<div class="modal-content modal-export">
<a href="#" class="close-x" aria-label="{{.Close}}">&times;</a>
<div class="modal-header"><h2>{{.Title}}</h2></div>
<div class="modal-body">
{{if .Help}}<p class="opacity-70">{{.Help}}</p>
{{end}}<form method="GET" action="{{.Action}}" data-export-form data-ajax="off">
{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">
{{end}}{{range $i, $c := .Choices}}{{if or $c.Select (gt (len $c.Options) 3)}}<div class="form-group">
<label for="{{$.ID}}-c{{$i}}">{{$c.Label}}</label>
<select id="{{$.ID}}-c{{$i}}" name="{{$c.Name}}" class="crud-select">
{{range $c.Options}}<option value="{{.Value}}"{{if eq .Value $c.Selected}} selected{{end}}>{{.Label}}</option>
{{end}}</select>
</div>
{{end}}{{end}}{{if .Dates}}<div class="export-dates">
<div class="form-group">
<label for="{{.ID}}-from">{{.FromLabel}}</label>
<input type="date" id="{{.ID}}-from" name="{{.FromName}}" class="crud-input" lang="en-GB" value="{{.Dates.From}}"{{if .Dates.Required}} required{{end}}>
</div>
<div class="form-group">
<label for="{{.ID}}-to">{{.ToLabel}}</label>
<input type="date" id="{{.ID}}-to" name="{{.ToName}}" class="crud-input" lang="en-GB" value="{{.Dates.To}}"{{if .Dates.Required}} required{{end}}>
</div>
</div>
{{end}}{{range $i, $t := .Toggles}}<div class="form-group">
<div class="flex items-center gap-10">
<div class="tswitch">
{{if $t.SendZero}}<input type="hidden" name="{{$t.Name}}" value="0">
{{end}}<input type="checkbox" class="tswitch-input" id="{{$.ID}}-t{{$i}}" name="{{$t.Name}}" value="1"{{if $t.Checked}} checked{{end}}>
<label for="{{$.ID}}-t{{$i}}" class="tswitch-label"><div class="ball"></div></label>
</div>
<label for="{{$.ID}}-t{{$i}}">{{$t.Label}}</label>
</div>
</div>
{{end}}{{range $i, $c := .Choices}}{{if not (or $c.Select (gt (len $c.Options) 3))}}<div class="form-group">
<div class="seg-toggle seg-full" role="radiogroup" aria-label="{{$c.Label}}">
{{range $c.Options}}<label><input type="radio" name="{{$c.Name}}" value="{{.Value}}"{{if eq .Value $c.Selected}} checked{{end}}><span>{{.Label}}</span></label>
{{end}}</div>
</div>
{{end}}{{end}}{{if .MultiFormat}}<div class="form-group">
<div class="seg-toggle seg-full" role="radiogroup" aria-label="{{.FormatLabel}}">
{{range $i, $f := .Formats}}<label><input type="radio" name="format" value="{{$f.Value}}" data-export-format{{if eq $i 0}} checked{{end}}><span>{{$f.Label}}</span></label>
{{end}}</div>
</div>
{{else}}<input type="hidden" name="format" value="{{.OnlyFormat}}" data-export-format>
{{end}}<div class="form-actions">
{{$submit := .SubmitLabel}}{{if .Submit}}{{$submit = .Submit}}{{end}}<button type="submit" class="btn btn-primary btn-icon-only" title="{{$submit}}" aria-label="{{$submit}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-download"></use></svg></button>
</div>
</form>
{{range .Links}}<p><a href="{{.Href}}" class="text-link-primary">{{.Label}}</a></p>
{{end}}</div>
</div>
</div>
<script src="/static/shared/export_modal.js" defer></script>`

var modalTmpl = template.Must(template.New("exportkit_modal").Parse(modalHTML))

func tr(t func(string) string, key string) string {
	if t != nil {
		if v := strings.TrimSpace(t(key)); v != "" && v != key {
			return v
		}
	}
	return SharedStrings("en")[key]
}

func Modal(c ModalConfig, t func(string) string) template.HTML {
	if c.ID == "" || c.Action == "" {
		logger.Error("exportkit: modal needs an id and an action id=%q action=%q", c.ID, c.Action)
		return ""
	}
	formats := c.Formats
	if len(formats) == 0 {
		formats = []Format{FormatCSV, FormatXLSX, FormatPDF}
	}
	type fopt struct{ Value, Label string }
	opts := make([]fopt, 0, len(formats))
	for _, f := range formats {
		opts = append(opts, fopt{string(f), tr(t, "exportkit.format_"+string(f))})
	}
	title := c.Title
	if title == "" {
		title = tr(t, "exportkit.title")
	}
	view := struct {
		ModalConfig
		Title       string
		Close       string
		FormatLabel string
		FromLabel   string
		ToLabel     string
		FromName    string
		ToName      string
		SubmitLabel string
		MultiFormat bool
		OnlyFormat  string
		Formats     []fopt
	}{
		ModalConfig: c,
		Title:       title,
		Close:       tr(t, "exportkit.close"),
		FormatLabel: tr(t, "exportkit.format"),
		FromLabel:   tr(t, "exportkit.from"),
		ToLabel:     tr(t, "exportkit.to"),
		FromName:    "from",
		ToName:      "to",
		SubmitLabel: tr(t, "exportkit.submit"),
		MultiFormat: len(opts) > 1,
		OnlyFormat:  opts[0].Value,
		Formats:     opts,
	}
	if c.Dates != nil {
		if c.Dates.FromName != "" {
			view.FromName = c.Dates.FromName
		}
		if c.Dates.ToName != "" {
			view.ToName = c.Dates.ToName
		}
	}
	var buf bytes.Buffer
	if err := modalTmpl.Execute(&buf, view); err != nil {
		logger.Error("exportkit: modal render failed id=%s err=%v", c.ID, err)
		return ""
	}
	return template.HTML(buf.String())
}
