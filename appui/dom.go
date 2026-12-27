package appui

import (
	"strings"

	"golang.org/x/net/html"
)

// Attr is an element's attribute, or "".
func Attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func HasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func HasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(Attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

func isEl(n *html.Node, tags ...string) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	for _, t := range tags {
		if n.Data == t {
			return true
		}
	}
	return len(tags) == 0
}

// Match reports whether an element fits a simple selector: a tag, #id, .class,
// [attr] and [attr=value] in any combination, without spaces. Commas separate
// alternatives.
func Match(n *html.Node, sel string) bool {
	if !isEl(n) {
		return false
	}
	for _, one := range strings.Split(sel, ",") {
		if matchOne(n, strings.TrimSpace(one)) {
			return true
		}
	}
	return false
}

func matchOne(n *html.Node, sel string) bool {
	if sel == "" {
		return false
	}
	i := strings.IndexAny(sel, "#.[")
	if i < 0 {
		i = len(sel)
	}
	if tag := sel[:i]; tag != "" && tag != n.Data {
		return false
	}
	for sel = sel[i:]; sel != ""; {
		if sel[0] == '[' {
			end := strings.IndexByte(sel, ']')
			if end < 0 {
				return false
			}
			key, val, eq := strings.Cut(sel[1:end], "=")
			if eq && Attr(n, key) != strings.Trim(val, `"'`) || !HasAttr(n, key) {
				return false
			}
			sel = sel[end+1:]
			continue
		}
		end := strings.IndexAny(sel[1:], "#.[")
		if end < 0 {
			end = len(sel) - 1
		}
		name := sel[1 : end+1]
		if sel[0] == '#' && Attr(n, "id") != name || sel[0] == '.' && !HasClass(n, name) {
			return false
		}
		sel = sel[end+1:]
	}
	return true
}

// Closest is the nearest element at or above n that fits the selector.
func Closest(n *html.Node, sel string) *html.Node {
	for ; n != nil; n = n.Parent {
		if Match(n, sel) {
			return n
		}
	}
	return nil
}

// All lists the elements below n that fit the selector, in page order.
func All(n *html.Node, sel string) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(p *html.Node) {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if Match(c, sel) {
				out = append(out, c)
			}
			walk(c)
		}
	}
	walk(n)
	return out
}

func First(n *html.Node, sel string) *html.Node {
	if all := All(n, sel); len(all) > 0 {
		return all[0]
	}
	return nil
}

// TextOf is the visible text below n with its white space collapsed.
func TextOf(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(p *html.Node) {
		if p.Type == html.TextNode {
			b.WriteString(p.Data)
			return
		}
		if isEl(p, "script", "style", "template", "svg", "select") {
			return
		}
		if isEl(p, "br") {
			b.WriteByte(' ')
		}
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// Remove takes an element out of the page.
func Remove(n *html.Node) {
	if n != nil && n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
}
