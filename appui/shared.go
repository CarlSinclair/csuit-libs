package appui

import (
	"net/http"
	"strings"

	"golang.org/x/net/html"
)

// shared reads what the scripts of uikit and sharedjs drive, which every product
// uses in the same way. It reports whether n was read.
func (c *Compiler) shared(b *builder, n *html.Node) bool {
	if w := when(n); w != nil {
		c.reveal(n)
		if kids := c.Children(n); len(kids) > 0 {
			b.add(&Node{T: Group, When: w, Children: kids})
		}
		return true
	}
	if id := Attr(n, "id"); id != "" && n.Data != "input" {
		if sw := First(c.doc, `[data-reveal=`+id+`]`); sw != nil {
			c.reveal(n)
			if kids := c.Children(n); len(kids) > 0 {
				b.add(&Node{T: Group, When: &When{Field: firstOf(Attr(sw, "id"), Attr(sw, "name")), Values: []string{""}, Not: true}, Children: kids})
			}
			return true
		}
	}
	switch {
	case HasAttr(n, "data-pp"):
		b.add(c.plans(n))
	case HasAttr(n, "data-api-root"):
		b.add(c.keys(n)...)
	case HasAttr(n, "data-faq-search-url"):
		b.add(&Node{T: Form, Method: "GET", URL: Attr(n, "data-faq-search-url"), Children: []*Node{
			{T: Input, Kind: "search", Name: "q", Label: labelOf(n), Placeholder: Attr(n, "placeholder")}}})
	case Attr(n, "id") == "preferences_language" && n.Data == "select":
		k := c.field(n)
		k.Action = &Action{Do: Call, Method: "POST", URL: languageURL(n), Enc: "form", Body: map[string]any{"language": "$value"}, Then: "reload"}
		b.add(k)
	case Attr(n, "id") == "tour_enabled":
		// The tour points at parts of the web page.
	case HasClass(n, "captcha-game-container"):
		k := &Node{T: Captcha, URL: "/api/captcha/", Label: TextOf(First(n, ".captcha-instructions p")), Labels: labelsOf(n)}
		if HasClass(n, "widget-captcha") {
			k.URL = "/api/widget/captcha/"
		}
		k.Labels["verified"] = TextOf(First(n, ".captcha-success-view p"))
		k.Labels["refresh"] = TextOf(First(n, ".refresh-captcha-btn"))
		b.add(k)
	case HasAttr(n, "data-tokenfield"):
		b.add(c.tokens(n))
	case HasAttr(n, "data-idfield"):
		b.add(c.idField(n))
	case HasClass(n, "dropdown"):
		c.dropdown(b, n)
	case HasAttr(n, "data-demo-seconds"):
		b.add(&Node{T: Count, Label: Attr(n, "data-demo-template"), Value: Attr(n, "data-demo-seconds")})
	default:
		return false
	}
	return true
}

// reveal takes the marks off a box whose fields the app shows and sends by its When.
func (c *Compiler) reveal(n *html.Node) {
	unhide(n)
	for _, f := range All(n, "input,select,textarea") {
		unset(f, "disabled")
	}
}

func unhide(n *html.Node) {
	unset(n, "hidden")
	for i, a := range n.Attr {
		if a.Key == "class" {
			var keep []string
			for _, k := range strings.Fields(a.Val) {
				if k != "hidden" && k != "d-none" {
					keep = append(keep, k)
				}
			}
			n.Attr[i].Val = strings.Join(keep, " ")
		}
	}
}

func unset(n *html.Node, key string) {
	for i, a := range n.Attr {
		if a.Key == key {
			n.Attr = append(n.Attr[:i:i], n.Attr[i+1:]...)
			return
		}
	}
}

func when(n *html.Node) *When {
	if f := Attr(n, "data-when-name"); f != "" {
		w := &When{Field: f, Keep: HasAttr(n, "data-when-keep")}
		if HasAttr(n, "data-when-not") {
			w.Not, w.Values = true, strings.Split(Attr(n, "data-when-not"), "|")
		} else {
			w.Values = strings.Split(Attr(n, "data-when-value"), "|")
		}
		return w
	}
	if k := Attr(n, "data-dest-kind"); k != "" {
		return &When{Field: "dest_kind", Values: strings.Fields(k)}
	}
	return nil
}

// labelsOf collects the texts a script takes from data-msg-* and data-label-*,
// and the plain data-* values under their own names.
func labelsOf(n *html.Node) map[string]string {
	out := map[string]string{}
	for _, a := range n.Attr {
		k, ok := strings.CutPrefix(a.Key, "data-")
		if !ok || a.Val == "" {
			continue
		}
		k = strings.TrimPrefix(strings.TrimPrefix(k, "msg-"), "label-")
		out[k] = a.Val
	}
	return out
}

func (c *Compiler) options(input *html.Node) []Option {
	var out []Option
	if list := c.ids[Attr(input, "list")]; list != nil {
		for _, o := range All(list, "option") {
			out = append(out, Option{Value: Attr(o, "data-id"), Text: Attr(o, "value"), Hint: TextOf(o)})
		}
	}
	return out
}

// tokens is a field of several picked entries.
func (c *Compiler) tokens(n *html.Node) *Node {
	k := &Node{T: Select, Kind: "search", Multiple: true, Max: Attr(n, "data-max")}
	in := First(n, "[data-tokenfield-input]")
	if in == nil {
		return k
	}
	k.Name, k.Label, k.Placeholder = Attr(in, "data-name"), c.fieldLabel(in), Attr(in, "placeholder")
	k.Options = c.options(in)
	for _, chip := range All(n, ".tokenfield-chip") {
		id, found := Attr(chip, "data-id"), false
		for i := range k.Options {
			if k.Options[i].Value == id {
				k.Options[i].On, found = true, true
			}
		}
		if !found {
			k.Options = append(k.Options, Option{Value: id, Text: strings.TrimSpace(strings.TrimSuffix(TextOf(chip), "×")), On: true})
		}
	}
	return k
}

// idField is a field where one entry is picked and its id is sent.
func (c *Compiler) idField(n *html.Node) *Node {
	k := &Node{T: Select, Kind: "search", ID: Attr(n, "id"), Label: c.fieldLabel(n), Placeholder: Attr(n, "placeholder"), Required: HasAttr(n, "required")}
	k.Options = c.options(n)
	if h := c.ids[Attr(n, "data-idfield")]; h != nil {
		k.Name = Attr(h, "name")
		for i := range k.Options {
			k.Options[i].On = k.Options[i].Value == Attr(h, "value")
		}
		Remove(h)
	}
	return k
}

func (c *Compiler) dropdown(b *builder, n *html.Node) {
	t, m := First(n, ".dropdown-trigger"), First(n, ".dropdown-menu")
	if t == nil || m == nil {
		b.add(c.Children(n)...)
		return
	}
	for _, sw := range All(m, "[data-col-toggle]") {
		if row := Closest(sw, ".flex"); row != nil {
			Remove(row)
		}
	}
	kids := c.Children(m)
	if len(kids) == 0 {
		return
	}
	for _, k := range kids {
		if k.T == Text && len(k.Spans) == 1 && k.Spans[0].Href != "" {
			k.T, k.Label, k.Action, k.Spans = Button, k.Spans[0].Text, &Action{Do: Go, Href: k.Spans[0].Href}, nil
		}
	}
	b.add(&Node{T: Menu, Label: labelOf(t), Icon: iconOf(t), Tone: buttonTone(t), Kind: buttonKind(t), Children: kids})
}

func (c *Compiler) bell(doc *html.Node) {
	n := First(doc, ".nk-root")
	if n == nil {
		return
	}
	c.page.Bell = &Node{T: Frame, Kind: "bell", URL: Attr(n, "data-prefix"), Labels: map[string]string{}}
	for _, a := range n.Attr {
		if k, ok := strings.CutPrefix(a.Key, "data-l-"); ok {
			c.page.Bell.Labels[k] = a.Val
		} else if k, ok := strings.CutPrefix(a.Key, "data-c-"); ok {
			c.page.Bell.Labels["cat_"+k] = a.Val
		}
	}
	Remove(n)
}

func languageURL(n *html.Node) string {
	if card := Closest(n, "[data-language-endpoint]"); card != nil {
		return Attr(card, "data-language-endpoint")
	}
	return "/settings/language"
}

// keys is the card of the API keys, which the app draws from what the API says.
func (c *Compiler) keys(n *html.Node) []*Node {
	k := &Node{T: APIKeys, URL: firstOf(Attr(n, "data-base"), "/account/api"), Labels: labelsOf(c.ids["api-messages"]), Value: Attr(n, "data-bot-id")}
	for _, id := range []string{"api-messages", "api-status", "api-body"} {
		if x := c.ids[id]; x != nil {
			Remove(x)
		}
	}
	return append(c.Children(n), k)
}

// FAQAnswer shows what a search of the questions at path found.
func FAQAnswer(path, title, none string) AnswerRule {
	return AnswerRule{Path: path, Do: func(_ *http.Request, got map[string]any) *Page {
		p := &Page{Title: title}
		for _, key := range []string{"items", "results", "faqs", "data"} {
			for _, e := range Items(got, key) {
				p.Nodes = append(p.Nodes, &Node{T: Fold, Open: true, Label: Str(e, "question"), Children: []*Node{Txt(Str(e, "answer"))}})
			}
		}
		if len(p.Nodes) == 0 {
			p.Nodes = append(p.Nodes, Txt(none))
		}
		return p
	}}
}
