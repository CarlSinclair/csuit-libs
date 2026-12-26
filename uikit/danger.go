package uikit

import (
	"bytes"
	"html/template"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type DangerRow struct {
	Icon   string // full sprite href
	Title  string
	Hint   string
	Href   string
	Danger bool
	Action template.HTML
}

type DangerCard struct {
	ID    string
	Title string
	Rows  []DangerRow
}

type ModalData struct {
	ID    string
	Title string
	Body  template.HTML
}

const dangerTemplates = `
{{define "danger"}}<section class="card card-danger" id="{{.ID}}">
<h2>{{.Title}}</h2>
{{range $i, $r := .Rows}}
<div class="flex flex-between security-row danger-row"><div class="security-row-label"><span>{{$r.Title}}{{if $r.Hint}}<br><small class="opacity-70">{{$r.Hint}}</small>{{end}}</span></div>{{if $r.Action}}{{$r.Action}}{{else}}<a href="{{$r.Href}}" class="btn btn-sm btn-icon-only {{if $r.Danger}}btn-danger{{else}}btn-secondary{{end}}" title="{{$r.Title}}" aria-label="{{$r.Title}}"><svg class="icon"><use href="{{$r.Icon}}"></use></svg></a>{{end}}</div>{{end}}
</section>{{end}}
{{define "danger_text_button"}}<button type="submit" class="btn btn-sm btn-secondary">{{.Title}}</button>{{end}}
{{define "danger_button"}}<button type="submit" class="btn btn-sm btn-icon-only {{if .Danger}}btn-danger{{else}}btn-secondary{{end}}" title="{{.Title}}" aria-label="{{.Title}}"><svg class="icon"><use href="{{.Icon}}"></use></svg></button>{{end}}
{{define "hint"}}<a href="#modal-module-hint" class="module-hint" data-hint-title="{{.Title}}" data-hint-body="{{.Body}}" aria-label="{{.Body}}"{{if .Video}} data-hint-video="{{.Video}}"{{if .Poster}} data-hint-poster="{{.Poster}}"{{end}}{{end}}{{if .Images}} data-hint-images="{{.Images}}"{{end}}><svg class="icon"><use href="{{.Icon}}"></use></svg></a>{{end}}
{{define "modal"}}<div id="{{.ID}}" class="modal"><a href="#" class="modal-close-overlay"></a><div class="modal-content"><a href="#" class="close-x">&times;</a>
<div class="modal-header"><h2>{{.Title}}</h2></div>
{{.Body}}
</div></div>{{end}}
`

var dangerTmpl = template.Must(template.New("uikit-danger").Parse(dangerTemplates))

func renderPart(name string, data any) template.HTML {
	var b bytes.Buffer
	if err := dangerTmpl.ExecuteTemplate(&b, name, data); err != nil {
		logger.Error("uikit: rendering %s failed: %v", name, err)
		return ""
	}
	return template.HTML(b.String())
}

func RenderDanger(c DangerCard) template.HTML {
	if c.ID == "" {
		c.ID = "danger-zone"
	}
	return renderPart("danger", c)
}

func RenderModal(m ModalData) template.HTML { return renderPart("modal", m) }

func DangerButton(iconHref, title string, danger bool) template.HTML {
	return renderPart("danger_button", map[string]any{"Icon": iconHref, "Title": title, "Danger": danger})
}

func DangerTextButton(title string) template.HTML {
	return renderPart("danger_text_button", map[string]any{"Title": title})
}

// HintDemo is Hint with the module's demo media in the modal, for modules the
// tenant already has. It never offers a purchase.
func HintDemo(app, featureKey, lang, title, body string) template.HTML {
	short, _, _ := strings.Cut(strings.ToLower(lang), "-")
	var video, poster string
	var images []string
	for _, d := range Demos(app, featureKey, short) {
		switch {
		case d.Video == "":
			images = append(images, d.Poster)
		case video == "":
			video, poster = d.Video, d.Poster
		}
	}
	return renderPart("hint", map[string]any{"Title": title, "Body": body, "Icon": SharedIcons + "#fa-question-mark", "Video": video, "Poster": poster, "Images": strings.Join(images, " ")})
}

func Hint(title, body string) template.HTML {
	return renderPart("hint", map[string]any{"Title": title, "Body": body, "Icon": SharedIcons + "#fa-question-mark"})
}
