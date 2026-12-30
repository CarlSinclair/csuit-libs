package appui

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func (c *Compiler) field(n *html.Node) *Node {
	kind := strings.ToLower(Attr(n, "type"))
	k := &Node{T: Input, ID: Attr(n, "id"), Name: Attr(n, "name"), Value: Attr(n, "value"), Placeholder: Attr(n, "placeholder"),
		Required: HasAttr(n, "required"), Disabled: HasAttr(n, "disabled"), ReadOnly: HasAttr(n, "readonly"),
		Min: Attr(n, "min"), Max: Attr(n, "max"), Step: Attr(n, "step"), Pattern: Attr(n, "pattern"), FormID: Attr(n, "form"), Multiple: HasAttr(n, "multiple")}
	if v, err := strconv.Atoi(Attr(n, "maxlength")); err == nil {
		k.MaxLen = v
	}
	k.Label = c.fieldLabel(n)
	switch n.Data {
	case "textarea":
		k.T, k.Value = TextArea, strings.TrimPrefix(rawText(n), "\n")
		return k
	case "select":
		k.T, k.Value = Select, ""
		for _, o := range All(n, "option") {
			opt := Option{Value: Attr(o, "value"), Text: TextOf(o), On: HasAttr(o, "selected"), Off: HasAttr(o, "disabled")}
			if !HasAttr(o, "value") {
				opt.Value = opt.Text
			}
			if isEl(o.Parent, "optgroup") {
				opt.Group = Attr(o.Parent, "label")
			}
			k.Options = append(k.Options, opt)
		}
		if a := c.rule(n); a != nil {
			k.Action = a
		}
		return k
	}
	switch kind {
	case "hidden":
		k.T, k.Label = Hidden, ""
		if k.Name == "" {
			return nil
		}
		return k
	case "submit", "image":
		return &Node{T: Button, Label: firstOf(k.Value, labelOf(n)), Tone: buttonTone(n), FormID: k.FormID, Action: &Action{Do: Submit, Name: k.Name, Value: k.Value, URL: Attr(n, "formaction")}}
	case "button", "reset":
		c.unhandled(n)
		return nil
	case "file":
		k.T, k.Accept, k.Value, k.Src = File, Attr(n, "accept"), "", Attr(n, "data-app-src")
		if own := Closest(n, "label"); own != nil && HasClass(own, "upload-dropzone") {
			// The box says what its button does, and what the field is called stands above it.
			k.Placeholder, k.Label = TextOf(own), fileLabel(n)
		}
		return k
	case "checkbox":
		k.T, k.Checked = Check, HasAttr(n, "checked")
		if HasAttr(n, "data-pick-box") {
			k.Kind = "pick"
		} else if HasClass(n, "tswitch-input") || Closest(n, ".switch") != nil {
			k.T = Switch
			if c.unnamed(n) {
				// The page shows the name beside the switch already.
				k.Kind = "plain"
			}
		} else if group, ok := c.boxes(n, k); ok {
			return group
		} else if l := c.labelEl(n); l != nil && Closest(n, "td") == nil && !c.ruled(n) && k.Label != "" && First(l, "a,img") == nil {
			// One yes or no is a switch, however the page draws it.
			k.T = Switch
		}
		if k.Value == "" {
			k.Value = "on"
		}
		if hint, col := Attr(n, "title"), columnOf(n); col != "" && hint != "" && hint != col && k.Label == hint {
			k.Label, k.Help = col, &Node{T: Button, Kind: "hint", Label: col, Hint: hint}
		}
		return k
	case "radio":
		return c.radio(n, k)
	}
	k.Kind = kind
	if Attr(n, "data-money") == "true" || HasAttr(n, "data-currency-input") {
		k.Kind = "money"
	} else if k.Kind == "" || k.Kind == "text" {
		switch Attr(n, "inputmode") {
		case "decimal", "numeric":
			k.Kind = Attr(n, "inputmode")
		default:
			k.Kind = ""
		}
	}
	if HasAttr(n, "data-time-picker") {
		k.Kind = "time"
	}
	if HasAttr(n, "data-color") && k.Kind == "" {
		k.Kind = "color"
	}
	if HasClass(n, "secret-masked") || HasAttr(n, "data-secret-track") {
		k.Kind = "password"
	}
	if HasClass(n, "live-search") {
		return c.lookup(n, k)
	}
	if u := Attr(n, "data-postal-lookup"); u != "" {
		k.Find, k.Labels = postal(n, u), map[string]string{"none": Attr(n, "data-postal-notfound"), "failed": Attr(n, "data-postal-failed")}
	}
	if list := c.ids[Attr(n, "list")]; list != nil {
		for _, o := range All(list, "option") {
			k.Options = append(k.Options, Option{Value: Attr(o, "value"), Text: firstOf(TextOf(o), Attr(o, "value"))})
		}
	}
	return k
}

// columnOf is the name of the table column an element is in.
func columnOf(n *html.Node) string {
	cell, table := Closest(n, "td"), Closest(n, "table")
	if cell == nil || table == nil {
		return ""
	}
	at := 0
	for p := cell.PrevSibling; p != nil; p = p.PrevSibling {
		if isEl(p, "td", "th") {
			at++
		}
	}
	if head := First(table, "thead"); head != nil {
		if heads := All(head, "th"); at < len(heads) {
			return TextOf(heads[at])
		}
	}
	return ""
}

// radio gathers all radios of one name into one field, at the first of them.
func (c *Compiler) radio(n *html.Node, k *Node) *Node {
	scope := Closest(n, "form")
	if scope == nil {
		scope = Closest(n, ".modal")
	}
	if scope == nil {
		scope = c.doc
	}
	first := true
	k.T, k.Value, k.Label = Radio, "", ""
	for _, r := range All(scope, "input[type=radio]") {
		if Attr(r, "name") != k.Name || c.invisible(r) && !HasClass(r, "sr-only") {
			continue
		}
		if first && r != n {
			return nil
		}
		first = false
		l := c.labelEl(r)
		o := Option{Value: Attr(r, "value"), Text: firstOf(TextOf(l), Attr(r, "aria-label"), Attr(r, "title")), On: HasAttr(r, "checked"), Off: HasAttr(r, "disabled")}
		k.Options = append(k.Options, o)
		k.Required = k.Required || HasAttr(r, "required")
	}
	if group := Closest(n, ".form-group,fieldset"); group != nil {
		for ch := group.FirstChild; ch != nil; ch = ch.NextSibling {
			if isEl(ch, "label", "legend") && First(ch, "input") == nil && Attr(ch, "for") != Attr(n, "id") {
				k.Label = TextOf(ch)
				break
			}
		}
	}
	return k
}

// unnamed reports whether a field only has a name for those who cannot see it.
func (c *Compiler) unnamed(n *html.Node) bool {
	l := c.labelEl(n)
	if l != nil && labelText(l, n) != "" {
		return false
	}
	return c.fieldLabel(n) != "" && c.fieldLabel(n) == firstOf(Attr(n, "aria-label"), Attr(n, "title"))
}

func (c *Compiler) labelEl(n *html.Node) *html.Node {
	if l := Closest(n, "label"); l != nil {
		return l
	}
	if id := Attr(n, "id"); id != "" {
		for _, l := range All(c.doc, "label[for]") {
			if Attr(l, "for") == id && !HasClass(l, "tswitch-label") {
				return l
			}
		}
	}
	return nil
}

func (c *Compiler) fieldLabel(n *html.Node) string {
	if Attr(n, "type") == "file" {
		if t := fileLabel(n); t != "" {
			return t
		}
	}
	if l := c.labelEl(n); l != nil {
		if t := labelText(l, n); t != "" {
			return t
		}
	}
	if group := Closest(n, ".form-group"); group != nil && len(All(group, "input[name],select[name],textarea[name]")) <= 2 {
		for _, l := range All(group, "label") {
			if t := labelText(l, n); t != "" && !HasClass(l, "tswitch-label") {
				return t
			}
		}
	}
	return firstOf(Attr(n, "aria-label"), Attr(n, "title"))
}

// labelText is what a label says of field n. The links in it stand beside the
// field, except in the text next to a box, which is read whole.
func labelText(l, n *html.Node) string {
	t := TextOf(l)
	if k := Attr(n, "type"); k == "checkbox" || k == "radio" {
		return t
	}
	for _, a := range All(l, "a,button") {
		if s := TextOf(a); s != "" {
			t = strings.Replace(t, s, "", 1)
		}
	}
	return strings.Join(strings.Fields(t), " ")
}

// claimed reports whether a label's text already went to its field.
func (c *Compiler) claimed(n *html.Node) bool {
	if HasClass(n, "tswitch-label") {
		return true
	}
	if id := Attr(n, "for"); id != "" {
		f := c.ids[id]
		return f != nil && !c.invisible(f)
	}
	group := Closest(n, ".form-group,fieldset")
	if group == nil {
		return false
	}
	fields := All(group, "input,select,textarea")
	visible := 0
	for _, f := range fields {
		if Attr(f, "type") != "hidden" && !c.invisible(f) {
			visible++
		}
	}
	return visible > 0 && visible <= 2 || visible > 2 && Attr(fields[0], "type") == "radio"
}

func (c *Compiler) label(b *builder, n *html.Node, look Span) {
	if f := First(n, "input,select,textarea"); f != nil {
		if k := c.field(f); k != nil {
			b.add(k)
		}
		b.beside(n)
		return
	}
	if c.claimed(n) {
		b.beside(n)
		return
	}
	look.Bold = true
	b.flush()
	b.inline(n, look)
	b.flush()
}

// helpOf is the help a control in a label opens, or nil if it does something else.
func (c *Compiler) helpOf(n *html.Node) *Node {
	if isHint(n) {
		return hintOf(n)
	}
	over := c.ids[Attr(n, "popovertarget")]
	if over == nil || over == Closest(n, "[popover]") {
		return nil
	}
	title := First(over, "h1,h2,h3")
	k := &Node{T: Button, Kind: "hint", Icon: "question-mark", Label: firstOf(TextOf(title), TextOf(n))}
	for _, x := range c.Children(over) {
		if x.T != Heading {
			k.Children = append(k.Children, x)
		}
	}
	return k
}

// beside reads the controls in a label, of which a question mark is about the field.
func (b *builder) beside(label *html.Node) {
	for _, x := range All(label, "a,button") {
		if help := b.c.helpOf(x); help != nil {
			b.flush()
			if l := len(b.out); First(label, "input,select,textarea") != nil && l > 0 && isField(b.out[l-1]) {
				b.out[l-1].Help = help
			} else {
				b.help = help
			}
			continue
		}
		b.read(x, Span{})
	}
}

func (c *Compiler) lookup(n *html.Node, k *Node) *Node {
	k.T = Lookup
	k.Find = &Find{URL: firstOf(Attr(n, "data-endpoint"), "/products/search/json"), Param: "q", Value: "id", Label: "name", Sub: "sku", Min: 2}
	if name := Attr(n, "data-app-name"); name != "" {
		k.Name, k.Value = name, Attr(n, "data-app-value")
		if shown := Attr(n, "value"); shown != "" && k.Value != "" {
			k.Options = append(k.Options, Option{Value: k.Value, Text: shown, On: true})
		}
	}
	if s := c.ids[Attr(n, "data-selection")]; s != nil {
		k.Multiple = Attr(s, "data-type") == "multiple"
		if in := Attr(s, "data-input-name"); in != "" {
			k.Name = in
		}
		for _, t := range All(s, ".tag") {
			if h := First(t, "input"); h != nil {
				k.Name = firstOf(Attr(h, "name"), k.Name)
				k.Options = append(k.Options, Option{Value: Attr(h, "value"), Text: strings.TrimSpace(strings.TrimSuffix(TextOf(t), "×")), On: true})
			}
		}
	}
	return k
}

// targets moves the hidden field a search writes its pick to onto the search
// itself, so that the app has one field to send and not two.
func (c *Compiler) targets(doc *html.Node) {
	for _, n := range All(doc, ".live-search[data-target-hidden]") {
		if h := c.ids[Attr(n, "data-target-hidden")]; h != nil && h.Parent != nil && Attr(h, "name") != "" {
			Set(n, "data-app-name", Attr(h, "name"))
			Set(n, "data-app-value", Attr(h, "value"))
			Remove(h)
		}
	}
}

// postal fills the address of a postal code in, as far as it is still empty.
func postal(n *html.Node, u string) *Find {
	country := Attr(n, "data-postal-country")
	if from := Attr(n, "data-postal-country-from"); from != "" {
		country = "{" + strings.TrimPrefix(from, "#") + "}"
	}
	f := &Find{URL: u + "?country=" + country, Param: "code", Path: "places", Label: "city,region_code", Fill: map[string]string{}}
	street := "street,district"
	if HasAttr(n, "data-postal-fill-district") {
		street = "street"
	}
	for key, member := range map[string]string{"street": street, "district": "district", "city": "city", "region": "region_code"} {
		if to := Attr(n, "data-postal-fill-"+key); to != "" {
			f.Fill[strings.TrimPrefix(to, "#")] = member
		}
	}
	return f
}
