package uikit

import (
	"bytes"
	"html/template"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// ModuleRow is one feature in the module list of a settings page. A row is
// either part of the plan, with a switch or a way to its settings, or locked,
// with a way to buy it.
type ModuleRow struct {
	Key   string // catalog key, also the name of its demo media
	Media string // media name when it is not Key
	Label string
	Hint  string

	Link     string // page with its settings, for a feature without a switch
	Field    string // form field of the switch; empty for a feature that has none
	ID       string // id of the switch, "module-<key>" when empty
	On       bool
	Disabled string // why the switch cannot be used; empty when it can
	Warn     *ModuleWarning

	Locked bool
	Price  string // monthly price of a locked module that can be bought alone
	Soon   bool   // locked and not on sale yet
}

// ModuleWarning says that a module is on but still needs setting up.
type ModuleWarning struct {
	Red             bool // it does nothing yet, instead of missing something optional
	Title, Body     string
	Link, LinkLabel string
}

type ModuleListData struct {
	App, Lang string
	Rows      []ModuleRow
	// Action makes every switch save itself through its own form. Without it
	// the switches belong to the form around the list.
	Action              string
	CSRFName, CSRFValue string
	Toggle              string // title of a switch
}

const moduleListTemplate = `<div class="card module-list" id="modules">
<h3 class="mt-0">{{t "billing.modules_title"}}</h3>
{{if .D.Action}}<form method="post" action="{{.D.Action}}" data-swap data-auto><input type="hidden" name="{{.D.CSRFName}}" value="{{.D.CSRFValue}}">{{end}}
<div class="module-grid">{{range .Mine}}<div class="module-row"><span class="module-name"><strong>{{.Label}}</strong>{{hint .}}{{with .Warn}}<a href="#modal-module-hint" class="module-hint settings-warning settings-warning-{{if .Red}}red{{else}}yellow{{end}}" data-hint-title="{{.Title}}" data-hint-body="{{.Body}}"{{if .Link}} data-hint-link="{{.Link}}" data-hint-link-label="{{.LinkLabel}}"{{end}} title="{{.Body}}" aria-label="{{.Body}}"><svg class="icon"><use href="{{$.Alert}}"></use></svg></a>{{end}}</span>
{{if .Field}}<div class="tswitch"{{if .Disabled}} title="{{.Disabled}}"{{end}}><input type="hidden" name="{{.Field}}" value="0"><input type="checkbox" class="tswitch-input" id="{{id .}}" name="{{.Field}}" value="1" aria-label="{{.Label}}"{{if .On}} checked{{end}}{{if .Disabled}} disabled aria-disabled="true"{{end}}><label for="{{id .}}" class="tswitch-label" title="{{if .Disabled}}{{.Disabled}}{{else}}{{$.D.Toggle}}{{end}}"><div class="ball"></div></label></div>
{{else if .Link}}<a href="{{.Link}}" class="btn btn-sm btn-secondary btn-icon-only" title="{{t "billing.module_settings"}}" aria-label="{{t "billing.module_settings"}}: {{.Label}}"><svg class="icon"><use href="{{$.Eye}}"></use></svg></a>{{end}}</div>{{end}}</div>
{{if .D.Action}}</form>{{end}}
{{if .Locked}}<h4 class="module-more">{{t "picker.addons"}}</h4>
<div class="module-grid">{{range .Locked}}<div class="module-row"><span class="module-name"><strong>{{.Label}}</strong>{{if .Soon}}{{hint .}}{{else}}<a href="/upgrade?feature={{.Key}}" class="module-hint" aria-label="{{.Label}}" title="{{.Label}}"><svg class="icon"><use href="{{$.Icon}}"></use></svg></a>{{end}}</span>
{{if .Soon}}<span class="badge">{{t "picker.soon"}}</span>{{else if .Price}}<a href="/upgrade?feature={{.Key}}" class="btn btn-secondary btn-sm">{{per .Price}}</a>{{else}}<a href="/billing" class="btn btn-secondary btn-sm">{{t "billing.change_plan"}}</a>{{end}}</div>{{end}}</div>{{end}}
</div>`

// ModuleList draws the modules of a plan with their switches, and below them
// the ones that can still be added.
func ModuleList(d ModuleListData) template.HTML {
	var mine, locked []ModuleRow
	for _, r := range d.Rows {
		if r.Locked {
			locked = append(locked, r)
		} else {
			mine = append(mine, r)
		}
	}
	text := upsellText(d.Lang)
	tmpl, err := template.New("modules").Funcs(template.FuncMap{
		"t":   func(key string) string { return text(key) },
		"per": func(price string) string { return text("upsell.per_month", price) },
		"id": func(r ModuleRow) string {
			if r.ID != "" {
				return r.ID
			}
			return "module-" + r.Key
		},
		"hint": func(r ModuleRow) template.HTML {
			media := r.Media
			if media == "" {
				media = r.Key
			}
			if r.Hint == "" {
				return ""
			}
			return HintDemo(d.App, media, d.Lang, r.Label, r.Hint)
		},
	}).Parse(moduleListTemplate)
	if err != nil {
		logger.Error("uikit: module list template is invalid: %v", err)
		return ""
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, map[string]any{"D": d, "Mine": mine, "Locked": locked, "Icon": SharedIcons + "#fa-question-mark", "Alert": SharedIcons + "#fa-alerts", "Eye": SharedIcons + "#fa-eye"}); err != nil {
		logger.Error("uikit: rendering the module list of %s failed: %v", d.App, err)
		return ""
	}
	return template.HTML(b.String())
}

const moduleLockTemplate = `<div class="module-lock"><svg class="icon"><use href="{{.Icons}}#fa-lock"></use></svg><span class="module-lock-name">{{.Label}}</span>{{if .Off}}<a href="{{.Off}}" class="btn btn-sm btn-secondary">{{t "billing.modules_title"}}</a>{{else}}<a href="/upgrade?feature={{.Key}}" class="module-hint" aria-label="{{.Label}}" title="{{.Label}}"><svg class="icon"><use href="{{.Icons}}#fa-question-mark"></use></svg></a><a href="/upgrade?feature={{.Key}}" class="btn btn-sm">{{t "billing.module_unlock"}}</a>{{end}}</div>`

// ModuleLock stands where a module's settings would be while the plan does not
// have it. off is the page of the module list when the plan has the module but
// it is switched off there.
func ModuleLock(lang, key, label, off string) template.HTML {
	text := upsellText(lang)
	tmpl, err := template.New("module_lock").Funcs(template.FuncMap{"t": func(key string) string { return text(key) }}).Parse(moduleLockTemplate)
	if err != nil {
		logger.Error("uikit: module lock template is invalid: %v", err)
		return ""
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, map[string]string{"Icons": SharedIcons, "Key": key, "Label": label, "Off": off}); err != nil {
		logger.Error("uikit: rendering the lock of %s failed: %v", key, err)
		return ""
	}
	return template.HTML(b.String())
}

const lockedSegmentTemplate = `<a href="/upgrade?feature={{.Key}}" class="seg-locked" title="{{.Label}}"><svg class="icon"><use href="{{.Icons}}#fa-lock"></use></svg><span>{{.Label}}</span></a>`

var lockedSegmentTmpl = template.Must(template.New("locked_segment").Parse(lockedSegmentTemplate))

// LockedSegment stands in a .seg-toggle for a choice that belongs to a module
// the plan does not have. Pressing it opens the offer of that module.
func LockedSegment(key, label string) template.HTML {
	var b bytes.Buffer
	if err := lockedSegmentTmpl.Execute(&b, map[string]string{"Icons": SharedIcons, "Key": key, "Label": label}); err != nil {
		logger.Error("uikit: rendering the locked choice of %s failed: %v", key, err)
		return ""
	}
	return template.HTML(b.String())
}
