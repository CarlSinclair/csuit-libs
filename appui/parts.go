package appui

import (
	"strings"

	"golang.org/x/net/html"
)

// shownText is what a control says to someone who sees it, without the words
// that are only for a screen reader.
func shownText(n *html.Node) string {
	if n == nil || HasClass(n, "sr-only") || HasClass(n, "visually-hidden") {
		return ""
	}
	if n.Type == html.TextNode {
		return strings.TrimSpace(n.Data)
	}
	if isEl(n, "svg", "script", "style", "template") {
		return ""
	}
	var parts []string
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if s := shownText(ch); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

const (
	menuTrigger = ".dropdown-trigger,summary"
	menuBody    = ".dropdown-menu,.account-dropdown-menu"
)

// menu is what a button opens below itself. The choice of the columns shown means
// nothing to the app, and a menu of one entry is that entry.
func (c *Compiler) menu(n *html.Node) (*Node, bool) {
	t, m := First(n, menuTrigger), First(n, menuBody)
	if t == nil || m == nil {
		return nil, false
	}
	for _, sw := range All(m, "[data-col-toggle]") {
		if row := Closest(sw, ".flex"); row != nil && row != m {
			Remove(row)
		}
	}
	kids := c.Children(m)
	if len(kids) == 0 {
		return nil, true
	}
	if one := kids[0]; len(kids) == 1 && one.T == Button {
		if icon := iconOf(t); icon != "" {
			one.Icon, one.Kind = icon, "icon"
			one.Label = firstOf(one.Label, labelOf(t))
		}
		one.Tone = "soft"
		return one, true
	}
	return &Node{T: Menu, Label: labelOf(t), Icon: iconOf(t), Tone: buttonTone(t), Kind: buttonKind(t), Children: kids}, true
}

// chip is the badge a text is written in.
func (c *Compiler) chip(n *html.Node, text string) Span {
	s := Span{Text: text}
	if color := firstOf(Attr(n, "data-color"), Attr(n, "data-service-color")); hexColor(color) {
		s.Tone, s.Color = "info", color
		if ink := firstOf(Attr(n, "data-text-color"), Attr(n, "data-service-text-color")); hexColor(ink) {
			s.Ink = ink
		}
		return s
	}
	for _, k := range strings.Fields(Attr(n, "class")) {
		for _, st := range c.styles() {
			if tone := st.badges[k]; tone != "" {
				s.Tone = tone
			}
		}
	}
	s.Tone = firstOf(s.Tone, toneOf(n), "info")
	return s
}

func hexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

// onlyChip is the badge that is all the text of a link, or the link itself.
func onlyChip(n *html.Node) *html.Node {
	if isBadge(n) {
		return n
	}
	for _, b := range All(n, "span,strong,div") {
		if isBadge(b) && TextOf(b) == TextOf(n) {
			return b
		}
	}
	return nil
}

// badgeTone is the meaning of the colour a style sheet fills a badge with.
func badgeTone(fill string) string {
	name, ok := strings.CutPrefix(fill, "var(--")
	if !ok {
		return ""
	}
	name, _, _ = strings.Cut(name, ",")
	for _, k := range [][2]string{{"success", "good"}, {"warning", "warn"}, {"danger", "bad"}, {"error", "bad"}, {"info", "info"}, {"primary", "accent"}, {"secondary", "soft"}, {"neutral", "soft"}} {
		if strings.Contains(name, k[0]) {
			return k[1]
		}
	}
	return ""
}

// files ties the picture shown below an upload to the field that replaces it.
func files(doc *html.Node) {
	for _, in := range All(doc, "input[type=file]") {
		group := Closest(in, ".form-group")
		if group == nil || HasAttr(in, "multiple") || len(All(group, "input[type=file]")) != 1 {
			continue
		}
		box := First(group, ".upload-preview")
		if box == nil {
			continue
		}
		if img := First(box, "img"); img != nil && Attr(img, "src") != "" {
			Set(in, "data-app-src", Attr(img, "src"))
			Remove(img)
		}
	}
}

// fileLabel is what an upload is for, which its own button does not say.
func fileLabel(n *html.Node) string {
	group := Closest(n, ".form-group")
	own := Closest(n, "label")
	if group == nil || own == nil || len(All(group, "input[type=file]")) != 1 {
		return ""
	}
	for _, l := range All(group, "label") {
		if l != own {
			return TextOf(l)
		}
	}
	return ""
}

// longChoice is how long the words of one choice of a group may be.
const longChoice = 40

// boxes gathers the boxes of one name that stand together into one field with
// several answers. It reports whether n belongs to such a group; the field is
// given for the first of them.
func (c *Compiler) boxes(n *html.Node, k *Node) (*Node, bool) {
	if k.Name == "" || HasClass(n, "tswitch-input") || Closest(n, "td") != nil || c.ruled(n) {
		return nil, false
	}
	var group []*html.Node
	at := n.Parent
	for step := 0; step < 4 && isEl(at) && !isEl(at, "form", "body", "main") && !HasClass(at, "card"); step++ {
		if group = named(at, k.Name); len(group) > 1 {
			break
		}
		at = at.Parent
	}
	if len(group) < 2 {
		return nil, false
	}
	for _, f := range All(at, "input,select,textarea") {
		if Attr(f, "type") != "hidden" && Attr(f, "name") != k.Name {
			return nil, false
		}
	}
	out := &Node{T: Radio, Kind: "grid", Name: k.Name, FormID: k.FormID, Multiple: true}
	if HasClass(at, "seg-toggle") {
		out.Kind = ""
	}
	for _, b := range group {
		l := c.labelEl(b)
		text := firstOf(TextOf(l), Attr(b, "aria-label"))
		if text == "" || len([]rune(text)) > longChoice || HasClass(b, "tswitch-input") || l != nil && First(l, "img,a,button") != nil {
			return nil, false
		}
		out.Options = append(out.Options, Option{Value: firstOf(Attr(b, "value"), "on"), Text: text, On: HasAttr(b, "checked"), Off: HasAttr(b, "disabled")})
	}
	if group[0] != n {
		return nil, true
	}
	if box := Closest(at, ".form-group,fieldset"); box != nil {
		for _, l := range All(box, "label,legend") {
			if First(l, "input") == nil && Closest(l, ".seg-toggle") == nil && Attr(l, "for") == "" {
				out.Label = TextOf(l)
				break
			}
		}
	}
	return out, true
}

func named(at *html.Node, name string) []*html.Node {
	var out []*html.Node
	for _, b := range All(at, "input[type=checkbox]") {
		if Attr(b, "name") == name {
			out = append(out, b)
		}
	}
	return out
}

// picked is one entry of a list that was put together, with the button that
// takes it out.
func (c *Compiler) picked(n *html.Node) *Node {
	if !HasClass(n, "ui-chip") && !(isBadge(n) && isEl(n, "span", "div")) {
		return nil
	}
	all := All(n, "button,a")
	if len(all) != 1 || all[0].Data != "button" || First(n, "input,select,textarea,form,table,img,p,ul") != nil {
		return nil
	}
	b := all[0]
	k := c.button(b)
	if k == nil {
		return nil
	}
	Remove(b)
	if text := TextOf(n); text != "" {
		k.Hint, k.Label = labelOf(b), text
	}
	k.Kind, k.Icon, k.Tone = "chip", "x", "soft"
	return k
}

// Save is the button that sends its form, drawn as a tick.
func Save(label string) *Node {
	return &Node{T: Button, Kind: "icon", Icon: "check", Label: label, Action: &Action{Do: Submit}}
}

// Tool is a button that is only an icon; label says what it does.
func Tool(icon, label, tone string, a *Action) *Node {
	return &Node{T: Button, Kind: "icon", Icon: icon, Label: label, Tone: firstOf(tone, "soft"), Action: a}
}

// Choice is a pick of one out of a few, shown side by side.
func Choice(name, label, value string, opts ...Option) *Node {
	k := Pick(name, label, value, opts...)
	k.T = Radio
	return k
}
