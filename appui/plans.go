package appui

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// plans reads the plan picker: one tab for each interval, in it a card with its
// own form for each plan, and a total the app keeps up to date.
func (c *Compiler) plans(n *html.Node) *Node {
	id := Attr(n, "id")
	for _, d := range All(n, "dialog") {
		key := Attr(d, "id")
		title := TextOf(First(d, "h2,h3"))
		for _, x := range All(d, ".pp-close,h2,h3") {
			Remove(x)
		}
		c.page.Sheets[key] = Sheet{Title: title, Nodes: c.Children(d)}
		Remove(d)
	}
	out := &Node{T: Tabs, ID: id}
	for _, i := range All(n, "[data-pp-interval]") {
		year := Attr(i, "value") == "year"
		t := TabItem{Key: Attr(i, "value"), Label: TextOf(Closest(i, "label")), Active: HasAttr(i, "checked")}
		for _, card := range All(n, "[data-pp-card]") {
			t.Nodes = append(t.Nodes, c.plan(n, card, year))
		}
		if f := First(n, ".pp-foot"); f != nil {
			t.Nodes = append(t.Nodes, Muted(TextOf(f)))
		}
		out.Tabs = append(out.Tabs, t)
	}
	return out
}

func (c *Compiler) plan(root, card *html.Node, year bool) *Node {
	suffix, price, per := "monthly", ".pp-price-month", ".pp-per-month"
	if year {
		suffix, price, per = "annual", ".pp-price-year", ".pp-per-year"
	}
	out := &Node{T: Card}
	title := Head(3, TextOf(First(card, ".pp-name")))
	for _, f := range All(card, ".pp-flag") {
		title.Spans = append(title.Spans, Span{Text: " "}, Span{Text: TextOf(f), Tone: "info"})
	}
	out.Children = append(out.Children, title)
	for _, sel := range []string{".pp-desc", price, ".pp-badge"} {
		if x := First(card, sel); x != nil && TextOf(x) != "" {
			out.Children = append(out.Children, Txt(TextOf(x)))
		}
	}
	form := First(card, "form")
	if form == nil {
		return out
	}
	f := c.formNode(Clone(form))
	if f == nil {
		return out
	}
	f.ID = ""
	var button *Node
	kids := f.Children
	f.Children = nil
	for _, k := range kids {
		switch {
		case k.Name == "interval":
			k.Value = "month"
			if year {
				k.Value = "year"
			}
			f.Children = append(f.Children, k)
		case k.T == Button:
			button = k
		default:
			f.Children = append(f.Children, k)
		}
	}
	base, err := strconv.Atoi(Attr(card, "data-"+suffix))
	if err != nil {
		base = 0
	}
	included := map[string]bool{}
	for _, k := range strings.Split(Attr(card, "data-includes"), ",") {
		included[k] = true
	}
	boxes := All(card, "[data-pp-addon]")
	if s := First(root, "[data-pp-shared]"); s != nil {
		boxes = append(boxes, All(s, "[data-pp-addon]")...)
	}
	adds := map[string]any{}
	covered := map[string]string{}
	mark := Attr(form, "id") + "-" + suffix + "-"
	for _, b := range boxes {
		for _, k := range strings.Split(Attr(b, "data-covers"), ",") {
			if k != "" {
				covered[k] = Attr(b, "data-key")
			}
		}
	}
	for _, b := range boxes {
		key := Attr(b, "data-key")
		if included[key] {
			continue
		}
		cents, err := strconv.Atoi(Attr(b, "data-"+suffix))
		if err != nil {
			cents = 0
		}
		adds[key] = cents
		row := Closest(b, ".pp-addon")
		k := &Node{T: Switch, ID: mark + key, Name: "addons", Value: key, Checked: HasAttr(b, "checked"), Label: TextOf(row)}
		if row != nil {
			name, amount := First(row, ".pp-addon-name"), First(row, ".pp-m")
			if year {
				amount = First(row, ".pp-y")
			}
			if TextOf(name) != "" {
				k.Label = strings.TrimSpace(TextOf(name) + "  " + TextOf(amount))
			}
		}
		if by := covered[key]; by != "" {
			k.When = &When{Field: mark + by, Values: []string{by}, Not: true}
		}
		f.Children = append(f.Children, k)
	}
	data := map[string]any{"base": base, "adds": adds, "field": "addons", "currency": Attr(root, "data-currency"), "per": TextOf(First(card, per))}
	if q := First(card, "[data-pp-qty]"); q != nil {
		k := c.field(q)
		k.FormID = ""
		k.Label = firstOf(TextOf(First(card, ".pp-unit-name")), k.Label)
		f.Children = append(f.Children, k)
		data["unit"] = map[string]any{"field": k.Name, "included": Attr(card, "data-unit-included"), "cents": Attr(card, "data-unit-"+suffix)}
	}
	f.Children = append(f.Children, &Node{T: Total, Label: TextOf(First(card, ".pp-total span")), Data: data})
	if button != nil {
		f.Children = append(f.Children, button)
	}
	out.Children = append(out.Children, f)
	for _, l := range All(card, ".pp-features li") {
		text := &Node{T: Text, Spans: []Span{{Text: "• "}}}
		for _, a := range All(l, "a") {
			if target := strings.TrimPrefix(Attr(a, "href"), "#"); target != "" {
				text.Spans = append(text.Spans, Span{Text: labelOf(a), Href: "#" + target})
			}
			Remove(a)
		}
		text.Spans = append([]Span{{Text: "• " + TextOf(l) + " "}}, text.Spans[1:]...)
		out.Children = append(out.Children, text)
	}
	return out
}
