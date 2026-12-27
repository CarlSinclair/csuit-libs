package appui

import (
	"encoding/json"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Rows is a Repeat of the rows given; blank is the row it adds, in which token
// stands for the row's own name. The buttons that add and remove rows are left
// out with nil Buttons, the app has its own.
func (c *Compiler) Rows(name, label string, rows []*html.Node, blank *html.Node, token string) *Node {
	out := &Node{T: Repeat, Name: name, Label: label}
	for _, r := range rows {
		out.Items = append(out.Items, c.Children(r))
	}
	if blank != nil {
		if token != "" {
			Swap(blank, token, "{"+name+"}")
		}
		out.Children = c.Children(blank)
	}
	return out
}

// Swap replaces a text in every attribute and text below n.
func Swap(n *html.Node, old, new string) {
	if n.Type == html.TextNode {
		n.Data = strings.ReplaceAll(n.Data, old, new)
	}
	for i := range n.Attr {
		n.Attr[i].Val = strings.ReplaceAll(n.Attr[i].Val, old, new)
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		Swap(ch, old, new)
	}
}

// Clone is a copy of n and everything below it, outside the document.
func Clone(n *html.Node) *html.Node {
	out := &html.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace, Attr: append([]html.Attribute(nil), n.Attr...)}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		out.AppendChild(Clone(ch))
	}
	return out
}

// Set gives n an attribute.
func Set(n *html.Node, key, val string) {
	Unset(n, key)
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

// Unset takes an attribute off n.
func Unset(n *html.Node, key string) { unset(n, key) }

// ShowWhen makes the elements fitting sel appear while the field has one of the
// values, in place of the script that shows and hides them.
func ShowWhen(doc *html.Node, sel, field string, values ...string) {
	for _, n := range All(doc, sel) {
		Set(n, "data-when-name", field)
		Set(n, "data-when-value", strings.Join(values, "|"))
	}
}

// ByID finds an element of the page.
func (c *Compiler) ByID(id string) *html.Node { return c.ids[strings.TrimPrefix(id, "#")] }

// Doc is the page being read.
func (c *Compiler) Doc() *html.Node { return c.doc }

// Path is the address of the page being read.
func (c *Compiler) Path() string { return c.page.URL }

// AddSheet gives the page one more sheet.
func (c *Compiler) AddSheet(id string, s Sheet) { c.page.Sheets[id] = s }

// Field reads one input, select or textarea.
func (c *Compiler) Field(n *html.Node) *Node { return c.field(n) }

// Labels are the data-msg-*, data-label-* and other data-* texts of n.
func Labels(n *html.Node) map[string]string {
	if n == nil {
		return map[string]string{}
	}
	return labelsOf(n)
}

// Hid is a hidden field.
func Hid(name, value string) *Node { return &Node{T: Hidden, Name: name, Value: value} }

// Fld is a field to type in; kind is as in an input's type.
func Fld(kind, name, label, value string) *Node {
	return &Node{T: Input, Kind: kind, Name: name, ID: name, Label: label, Value: value}
}

// Pick is a choice out of a list.
func Pick(name, label, value string, opts ...Option) *Node {
	for i := range opts {
		opts[i].On = opts[i].Value == value
	}
	return &Node{T: Select, Name: name, ID: name, Label: label, Options: opts}
}

// Box is a card.
func Box(kids ...*Node) *Node { return &Node{T: Card, Children: kids} }

// Row puts nodes side by side.
func Row(kids ...*Node) *Node { return &Node{T: Line, Children: kids} }

// Post is a form; its last child is usually a button with Sent.
func Post(url, enc string, kids ...*Node) *Node {
	return &Node{T: Form, Method: "POST", URL: url, Enc: enc, Children: kids}
}

// Sent is a button that sends its form.
func Sent(label string) *Node { return Btn(label, "", &Action{Do: Submit}) }

// Muted is a text of less weight.
func Muted(s string) *Node { return &Node{T: Text, Spans: []Span{{Text: s, Muted: true}}} }

// Fact is a named value on one line.
func Fact(name, value string) *Node {
	return &Node{T: Text, Spans: []Span{{Text: name + ": ", Muted: true}, {Text: value}}}
}

// Warned is a text that stands out; tone is "bad", "warn", "good" or "info".
func Warned(tone, s string) *Node { return &Node{T: Alert, Tone: tone, Children: []*Node{Txt(s)}} }

// The getters read what a script would get as JSON. What is not there is empty.

func Str(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func Int(m map[string]any, key string) int64 {
	switch v := m[key].(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		if f, err := v.Float64(); err == nil {
			return int64(f)
		}
	case string:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func Float(m map[string]any, key string) float64 {
	if v, ok := m[key].(json.Number); ok {
		if f, err := v.Float64(); err == nil {
			return f
		}
	}
	return 0
}

func Is(m map[string]any, key string) bool {
	v, ok := m[key].(bool)
	return ok && v
}

func Obj(m map[string]any, key string) map[string]any {
	v, ok := m[key].(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return v
}

func Items(m map[string]any, key string) []map[string]any {
	list, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		if o, ok := v.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

// Texts is a list of plain values.
func Texts(m map[string]any, key string) []string {
	list, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, v := range list {
		switch x := v.(type) {
		case string:
			out = append(out, x)
		case json.Number:
			out = append(out, x.String())
		}
	}
	return out
}
