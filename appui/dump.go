package appui

import (
	"fmt"
	"io"
	"strings"
)

// Dump writes a page as indented text, for reading what the app will show.
func Dump(w io.Writer, p *Page) {
	fmt.Fprintf(w, "# %s  (%s) person=%q nav=%d\n", p.Title, p.URL, p.Person, len(p.Nav))
	if p.Flash != nil {
		fmt.Fprintf(w, "flash %s %s\n", p.Flash.Kind, p.Flash.Text)
	}
	dump(w, p.Nodes, 0)
	for id, s := range p.Sheets {
		fmt.Fprintf(w, "== sheet %s %q\n", id, s.Title)
		dump(w, s.Nodes, 1)
	}
	for _, u := range p.Unhandled {
		fmt.Fprintln(w, "UNHANDLED", u)
	}
}

func dump(w io.Writer, list []*Node, depth int) {
	pad := strings.Repeat("  ", depth)
	for _, n := range list {
		text := ""
		for _, s := range n.Spans {
			t := s.Text
			if s.Icon != "" {
				t = "{" + s.Icon + "}"
			}
			if s.Tone != "" {
				t = "[" + s.Tone + s.Color + ":" + t + "]"
			}
			if s.Help != nil {
				t = "{?" + clip(s.Help.Hint) + "}"
			}
			if s.Href != "" {
				t = "<" + t + "|" + s.Href + ">"
			}
			text += t
		}
		fmt.Fprintf(w, "%s%s", pad, n.T)
		for _, kv := range [][2]string{{"", text}, {"label", n.Label}, {"name", n.Name}, {"val", n.Value}, {"kind", n.Kind}, {"icon", n.Icon}, {"tone", n.Tone}, {"url", n.Method + n.URL}, {"src", n.Src}, {"hint", n.Hint}, {"confirm", n.Confirm}, {"align", n.Align}} {
			if kv[1] != "" {
				fmt.Fprintf(w, " %s=%q", kv[0], clip(kv[1]))
			}
		}
		if n.Size > 0 {
			fmt.Fprintf(w, " size=%d", n.Size)
		}
		if n.Help != nil {
			fmt.Fprintf(w, " help=%q", clip(n.Help.Hint))
		}
		if n.Action != nil {
			fmt.Fprintf(w, " -> %s %s%s%s", n.Action.Do, n.Action.Href, n.Action.Target, n.Action.URL)
		}
		if len(n.Options) > 0 {
			fmt.Fprintf(w, " opts=%d", len(n.Options))
		}
		fmt.Fprintln(w)
		dump(w, n.Children, depth+1)
		for _, t := range n.Tabs {
			fmt.Fprintf(w, "%s  tab %s %s active=%v\n", pad, t.Label, t.Href, t.Active)
			dump(w, t.Nodes, depth+2)
		}
		if n.T == Table {
			fmt.Fprintf(w, "%s  cols %q\n", pad, n.Cols)
			for i, r := range n.Rows {
				if i > 1 {
					fmt.Fprintf(w, "%s  ... %d rows\n", pad, len(n.Rows))
					break
				}
				for _, c := range r.Cells {
					fmt.Fprintf(w, "%s  |\n", pad)
					dump(w, c, depth+2)
				}
			}
		}
	}
}

func clip(s string) string {
	if len(s) > 70 {
		return s[:70] + "…"
	}
	return s
}
