package uikit

import (
	"html/template"
	"strconv"
)

// UsageBadge is the "used/limit" counter shown beside a plan-capped list. It
// warns from 80 percent of the cap and marks the cap itself. No cap, no badge.
func UsageBadge(lang string, used, limit int) template.HTML {
	if limit <= 0 {
		return ""
	}
	class, key := "badge-secondary", "usage.used"
	switch {
	case used >= limit:
		class, key = "badge-danger", "usage.full"
	case used*5 >= limit*4:
		class, key = "badge-warning", "usage.near"
	}
	title := template.HTMLEscapeString(BillingText(lang, key))
	return template.HTML(`<span class="badge ` + class + `" title="` + title + `" aria-label="` + title + `">` + strconv.Itoa(used) + `/` + strconv.Itoa(limit) + `</span>`)
}
