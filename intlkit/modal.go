package intlkit

import (
	"bytes"
	"html/template"
	"maps"
	"slices"

	"github.com/CarlSinclair/csuit-libs/currency"
	"github.com/CarlSinclair/csuit-libs/logger"
)

const iconHref = "/static/ui/ui-icons.svg#"

// Language is a language the app can show.
type Language struct {
	Code string
	Name string
}

// Target is one thing that can be named and priced: a product, a variant, a plan.
type Target struct {
	ID     string
	Label  string
	Names  string
	Prices string
}

// Field is one translatable text, or one price component, of a target that has
// more than a name and a price.
type Field struct {
	Key       string
	Label     string
	Price     bool
	Multiline bool
}

// Entry is one stored value of a Field, listed with a delete button.
type Entry struct{ Target, Field, Choice, Value string }

// Dialog describes the translate button and modal for one list row. The forms
// post target, choice and value (plus remove=1 to delete) to Action. When Fields
// is set they also post field, and Entries lists what is stored.
type Dialog struct {
	ID        string
	Title     string
	Action    string
	CSRFName  string
	CSRF      string
	Lang      string
	BaseCur   string
	Languages []Language
	Targets   []Target
	Fields    []Field
	Entries   []Entry
	// PricesOnly is for rows whose text is not translated here: the dialog
	// offers currencies alone and is worded for prices.
	PricesOnly bool
}

type entry struct{ Target, Label, Field, FieldLabel, Choice, Value string }

var dialogTmpl = template.Must(template.New("intl").Parse(`<a href="#{{.D.ID}}" class="btn btn-sm btn-secondary btn-icon-only" title="{{.T.intl_title}}" aria-label="{{.T.intl_title}}"><svg class="icon" aria-hidden="true"><use href="{{.Icons}}fa-translate"></use></svg></a>
<div id="{{.D.ID}}" class="modal"><a href="#" class="modal-close-overlay" aria-label="{{.T.intl_close}}"></a><div class="modal-content crud-modal-content"><a href="#" class="close-x" title="{{.T.intl_close}}" aria-label="{{.T.intl_close}}">&times;</a>
<h3>{{.T.intl_title}}: {{.D.Title}}</h3><p class="opacity-70">{{.T.intl_hint}}</p>
<form method="POST" action="{{.D.Action}}" class="intl-add flex gap-10 flex-wrap items-center"><input type="hidden" name="{{.D.CSRFName}}" value="{{.D.CSRF}}"><input type="hidden" name="dialog" value="{{.D.ID}}">
{{if gt (len .D.Targets) 1}}<select name="target" aria-label="{{.T.intl_item}}">{{range .D.Targets}}<option value="{{.ID}}">{{.Label}}</option>{{end}}</select>{{else}}{{range .D.Targets}}<input type="hidden" name="target" value="{{.ID}}">{{end}}{{end}}
{{if .D.Fields}}<select name="field" aria-label="{{.T.intl_item}}">{{range .D.Fields}}<option value="{{.Key}}">{{.Label}}</option>{{end}}</select>{{end}}
<input type="text" name="choice" list="{{.D.ID}}-list" required autocomplete="off" aria-label="{{.T.intl_choice}}" placeholder="{{.T.intl_choice}}">
<datalist id="{{.D.ID}}-list">{{range .Languages}}<option value="{{.Code}}">{{.Name}}</option>{{end}}{{range .Codes}}<option value="{{.}}">{{.}}</option>{{end}}</datalist>
{{if .Multiline}}<textarea name="value" required rows="3" aria-label="{{.T.intl_value}}" placeholder="{{.T.intl_value}}"></textarea>{{else}}<input type="text" name="value" required maxlength="200" aria-label="{{.T.intl_value}}" placeholder="{{.T.intl_value}}">{{end}}
<button type="submit" class="btn btn-sm btn-primary btn-icon-only" title="{{.T.intl_add}}" aria-label="{{.T.intl_add}}"><svg class="icon" aria-hidden="true"><use href="{{.Icons}}fa-plus"></use></svg></button></form>
{{range .Entries}}<form method="POST" action="{{$.D.Action}}" class="flex gap-10 items-center"><input type="hidden" name="{{$.D.CSRFName}}" value="{{$.D.CSRF}}"><input type="hidden" name="dialog" value="{{$.D.ID}}"><input type="hidden" name="target" value="{{.Target}}">{{if .Field}}<input type="hidden" name="field" value="{{.Field}}">{{end}}<input type="hidden" name="choice" value="{{.Choice}}"><input type="hidden" name="remove" value="1">
<span>{{if gt (len $.D.Targets) 1}}{{.Label}}: {{end}}{{if .FieldLabel}}{{.FieldLabel}}: {{end}}<strong>{{.Choice}}</strong> {{.Value}}</span><button type="submit" class="btn btn-sm btn-danger btn-icon-only" title="{{$.T.intl_remove}}" aria-label="{{$.T.intl_remove}}"><svg class="icon" aria-hidden="true"><use href="{{$.Icons}}fa-trash"></use></svg></button></form>{{end}}
</div></div>`))

// Render returns the button and modal for one row.
func Render(d Dialog) template.HTML {
	var entries []entry
	for _, t := range d.Targets {
		names, err := Names(t.Names)
		if err != nil {
			logger.Error("intlkit: target=%q: %v", t.ID, err)
		}
		for _, code := range slices.Sorted(maps.Keys(names)) {
			entries = append(entries, entry{Target: t.ID, Label: t.Label, Choice: code, Value: names[code]})
		}
		prices, err := currency.ParseOverrides(t.Prices)
		if err != nil {
			logger.Error("intlkit: target=%q stored price overrides unreadable: %v", t.ID, err)
		}
		for _, code := range prices.Currencies() {
			entries = append(entries, entry{Target: t.ID, Label: t.Label, Choice: code, Value: Amount(prices[code])})
		}
	}
	hasText, hasPrice, multiline := len(d.Fields) == 0 && !d.PricesOnly, len(d.Fields) == 0, false
	labels := map[string]string{}
	for _, f := range d.Fields {
		labels[f.Key] = f.Label
		hasPrice = hasPrice || f.Price
		hasText = hasText || !f.Price
		multiline = multiline || f.Multiline
	}
	for _, e := range d.Entries {
		var label string
		for _, t := range d.Targets {
			if t.ID == e.Target {
				label = t.Label
			}
		}
		entries = append(entries, entry{Target: e.Target, Label: label, Field: e.Field, FieldLabel: labels[e.Field], Choice: e.Choice, Value: e.Value})
	}
	var codes []string
	for _, code := range currency.Supported() {
		if hasPrice && code != currency.Normalize(d.BaseCur) {
			codes = append(codes, code)
		}
	}
	languages := d.Languages
	if !hasText {
		languages = nil
	}
	words := text(d.Lang)
	if d.PricesOnly {
		for _, key := range []string{"intl_title", "intl_hint", "intl_choice", "intl_value"} {
			if v := words[key+"_price"]; v != "" {
				words[key] = v
			} else {
				logger.Error("intlkit: locale %q has no %s_price", d.Lang, key)
			}
		}
	}
	var buf bytes.Buffer
	data := map[string]any{"D": d, "T": words, "Codes": codes, "Languages": languages, "Multiline": multiline, "Entries": entries, "Icons": iconHref}
	if err := dialogTmpl.Execute(&buf, data); err != nil {
		logger.Error("intlkit: render dialog %q: %v", d.ID, err)
		return ""
	}
	return template.HTML(buf.String())
}
