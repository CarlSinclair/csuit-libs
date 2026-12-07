package notifykit

import (
	"html"
	"sort"
	"strings"
)

type Labels struct {
	Title, Empty, History, Back, MarkGroup, Prev, Next, Close, Error string
	Categories                                                       map[string]string
}

func BellHTML(prefix, csrf, iconHref string, l Labels) string {
	var b strings.Builder
	attr := func(k, v string) {
		b.WriteString(" ")
		b.WriteString(k)
		b.WriteString(`="`)
		b.WriteString(html.EscapeString(v))
		b.WriteString(`"`)
	}
	b.WriteString(`<div class="nk-root" data-notifykit="1" data-keep-live="1"`)
	attr("data-prefix", strings.TrimRight(prefix, "/"))
	attr("data-csrf", csrf)
	attr("data-l-title", l.Title)
	attr("data-l-empty", l.Empty)
	attr("data-l-history", l.History)
	attr("data-l-back", l.Back)
	attr("data-l-markgroup", l.MarkGroup)
	attr("data-l-prev", l.Prev)
	attr("data-l-next", l.Next)
	attr("data-l-close", l.Close)
	attr("data-l-error", l.Error)
	cats := make([]string, 0, len(l.Categories))
	for c := range l.Categories {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, c := range cats {
		attr("data-c-"+c, l.Categories[c])
	}
	b.WriteString(`>`)
	if iconHref != "" {
		b.WriteString(`<svg class="nk-icon" aria-hidden="true"><use href="`)
		b.WriteString(html.EscapeString(iconHref))
		b.WriteString(`"></use></svg>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}
