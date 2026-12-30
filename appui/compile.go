package appui

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// RuleSet is what a product adds for the controls its scripts drive. All of a
// product's rules see every page; a rule that only fits one page names an
// element only that page has.
type RuleSet struct {
	// Buttons turn an element fitting the selector into a button with the action
	// returned. A nil action leaves the element out.
	Buttons []ButtonRule
	// Nodes replace an element, children included, with the nodes returned.
	Nodes []NodeRule
	// Forms finish a form a script sends.
	Forms []FormRule
	// Answers turn what a script gets as JSON into a page, which opens over the one shown.
	Answers []AnswerRule
	// Problem puts a refusal answered as JSON in the person's words, which the app
	// gets as its message. "" leaves the answer as it is.
	Problem func(r *http.Request, got map[string]any) string
	// Drop lists selectors of elements the app has no use for.
	Drop []string
	// Prepare may change the document before it is read.
	Prepare []func(doc *html.Node, page *Page)
	// Finish may change the page after it was read.
	Finish []func(doc *html.Node, page *Page)
	// Show lists selectors of elements a script reveals and the app shows at once.
	Show []string
	// Style is the product's own style sheet, read once with ReadStyle.
	Style *Style
	// Signed reports whether the request is one of someone signed in, for pages that
	// show neither the menu nor the account.
	Signed func(r *http.Request) bool
}

// AnswerRule reads the JSON answered at an address fitting Path, in which * stands
// for one step. A list arrives as "items". A nil page sends the JSON as it is.
type AnswerRule struct {
	Path string
	Do   func(r *http.Request, got map[string]any) *Page
}

type FormRule struct {
	Sel string
	Do  func(n *html.Node, f *Node)
}

type ButtonRule struct {
	Sel string
	Do  func(n *html.Node) *Action
}

type NodeRule struct {
	Sel string
	Do  func(n *html.Node, c *Compiler) []*Node
}

type Compiler struct {
	rules *RuleSet
	page  *Page
	ids   map[string]*html.Node
	doc   *html.Node
	form  *html.Node
}

var alwaysDrop = []string{"script", "style", "noscript", "link", "meta", "head", "footer.footer", ".field-icon", ".close-x", ".modal-close-overlay",
	"#flash-messages-container", ".skip-link", "[data-scroll-to-top]", "#scroll-top-btn", "#scroll-bottom-btn", ".admin-topbar-nav-toggle", "#dark-switch",
	"#feedback-trigger-btn", "#feedback-modal", "#ui-reauth", "#modal-module-hint", "[data-col-toggle]", ".col-toggle", "[data-back-link]",
	".password-toggle", ".secret-reveal-toggle", "dialog", "[data-over-close]", "[data-tour-replay]", "[data-tour-toggle]", ".nk-root"}

// Compile reads a rendered page. pageURL is the address it was asked for.
func Compile(src []byte, pageURL string, rules *RuleSet) (*Page, error) {
	doc, err := html.Parse(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("appui: parse %s: %w", pageURL, err)
	}
	if rules == nil {
		rules = &RuleSet{}
	}
	p := &Page{URL: pageURL, Sheets: map[string]Sheet{}}
	c := &Compiler{rules: rules, page: p, doc: doc, ids: map[string]*html.Node{}}
	for _, f := range rules.Prepare {
		f(doc, p)
	}
	phones(doc)
	files(doc)
	tiles(doc)
	for _, n := range All(doc, "[id]") {
		if _, taken := c.ids[Attr(n, "id")]; !taken {
			c.ids[Attr(n, "id")] = n
		}
	}
	c.targets(doc)
	c.inside(doc)
	c.head(doc)
	c.bell(doc)
	c.nav(doc)
	p.Title = withoutBrand(p.Title, p.Brand)
	p.Center = signIn(doc)
	body := First(doc, "main")
	if body == nil {
		body = First(doc, "body")
	}
	if body == nil {
		return nil, fmt.Errorf("appui: %s has no body", pageURL)
	}
	if over := First(doc, "[data-over]"); over != nil {
		p.Over, body = true, over
		if h := First(over, "h1,h2,h3"); h != nil {
			p.Title = TextOf(h)
			Remove(h)
		}
	}
	if secs, err := strconv.Atoi(Attr(body, "data-poll")); err == nil && secs > 0 {
		p.Refresh = secs
	}
	for _, m := range All(doc, ".modal") {
		id := Attr(m, "id")
		if id == "" || c.dropped(m) {
			continue
		}
		s := Sheet{}
		content := First(m, ".modal-content")
		if content == nil {
			content = m
		}
		if h := First(content, "h1,h2,h3"); h != nil {
			if a := First(h, "a[data-hint-body]"); a != nil {
				s.Help = hintOf(a)
				Remove(a)
			}
			s.Title = TextOf(h)
			c.hoist(h)
		}
		s.Nodes = withoutClose(c.Children(content))
		p.Sheets[id] = s
	}
	p.Nodes = c.Children(body)
	if p.Over {
		p.Nodes = withoutClose(p.Nodes)
	}
	c.titled()
	for _, f := range rules.Finish {
		f(doc, p)
	}
	return p, nil
}

// withoutBrand is the name of a page without the product's, which a browser's tab
// shows after it.
func withoutBrand(title, brand string) string {
	if brand == "" {
		return title
	}
	for _, sep := range []string{" - ", " | ", " · "} {
		if t, ok := strings.CutSuffix(title, sep+brand); ok {
			return t
		}
	}
	return title
}

// signIn reports whether the page is one of those to sign in with.
func signIn(doc *html.Node) bool {
	return First(doc, ".auth-shell,[data-magic-form],form.auth-form") != nil
}

// titled takes the page's name from its first heading, which keeps what stands
// beside it.
func (c *Compiler) titled() {
	p := c.page
	if len(p.Nodes) == 0 {
		return
	}
	first := p.Nodes[0]
	if first.T == Line && len(first.Children) > 0 && first.Children[0].T == Heading && first.Children[0].Level == 1 {
		p.Title, first.Kind = first.Children[0].Plain(), "title"
		return
	}
	if first.T != Heading || first.Level != 1 {
		return
	}
	p.Title = first.Plain()
	for _, s := range first.Spans {
		if s.Help != nil {
			p.Nodes[0] = &Node{T: Line, Kind: "title", Children: []*Node{first}}
			return
		}
	}
	p.Nodes = p.Nodes[1:]
}

// phones puts the one field that is sent in place of a split phone field, whose
// parts only a script joins.
func phones(doc *html.Node) {
	for _, g := range All(doc, ".phone-input-group") {
		var sent *html.Node
		for _, n := range All(doc, "input[id]") {
			if Attr(n, "id") == Attr(g, "data-hidden-id") {
				sent = n
				break
			}
		}
		if sent == nil || g.Parent == nil {
			continue
		}
		for _, part := range All(g, "input") {
			for _, k := range []string{"required", "disabled", "form"} {
				if HasAttr(part, k) && !HasAttr(sent, k) {
					Set(sent, k, Attr(part, k))
				}
			}
			if t := Attr(part, "aria-label"); t != "" {
				Set(sent, "aria-label", t)
			}
		}
		Remove(sent)
		Set(sent, "type", "phone")
		g.Parent.InsertBefore(sent, g)
		Remove(g)
	}
}

// tiles gives the texts side by side in a figure's card a line each.
func tiles(doc *html.Node) {
	for _, card := range All(doc, ".stat-card") {
		for ch := card.FirstChild; ch != nil; {
			next := ch.NextSibling
			if isEl(ch, "span", "strong") && !isBadge(ch) {
				line := &html.Node{Type: html.ElementNode, Data: "div"}
				card.InsertBefore(line, ch)
				card.RemoveChild(ch)
				line.AppendChild(ch)
			}
			ch = next
		}
	}
}

// inside ties the fields of a sheet that stands within a form to that form, since
// the app opens the sheet apart from it.
func (c *Compiler) inside(doc *html.Node) {
	for i, m := range All(doc, ".modal") {
		f := Closest(m, "form")
		if f == nil {
			continue
		}
		id := Attr(f, "id")
		if id == "" {
			id = "form-of-sheet-" + strconv.Itoa(i)
			Set(f, "id", id)
			c.ids[id] = f
		}
		for _, k := range All(m, "input,select,textarea,button") {
			if !HasAttr(k, "form") && Closest(k, "form") == f {
				Set(k, "form", id)
			}
		}
	}
}

// hoist takes a sheet's heading out, but keeps the controls beside its text.
func (c *Compiler) hoist(h *html.Node) {
	parent := h.Parent
	for _, a := range All(h, "a,button") {
		if a.Parent != nil {
			a.Parent.RemoveChild(a)
			parent.InsertBefore(a, h)
		}
	}
	parent.RemoveChild(h)
}

func (c *Compiler) head(doc *html.Node) {
	p := c.page
	if h := First(doc, "html"); h != nil {
		p.Lang, p.RTL, p.Zone = Attr(h, "lang"), Attr(h, "dir") == "rtl", Attr(h, "data-tz")
	}
	p.Title = TextOf(First(doc, "title"))
	for _, m := range All(doc, "meta") {
		if Attr(m, "name") == "csrf-token" {
			p.CSRF = Attr(m, "content")
		}
	}
	if b := First(doc, "body"); b != nil && HasAttr(b, "data-push-prefix") {
		if scope := Attr(b, "data-push-scope"); scope == "" || First(doc, scope) != nil {
			p.Push = &Push{Prefix: Attr(b, "data-push-prefix"), Test: Attr(b, "data-push-native-test"), Field: firstOf(Attr(b, "data-push-native-field"), "channel")}
		}
	}
	if t := First(doc, "template[data-flash-toast]"); t != nil {
		text := ""
		for ch := t.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type == html.TextNode {
				text += ch.Data
			} else {
				text += TextOf(ch)
			}
		}
		if text = strings.TrimSpace(text); text != "" {
			p.Flash = &Flash{Kind: Attr(t, "data-type"), Text: text}
		}
		Remove(t)
	}
}

func (c *Compiler) nav(doc *html.Node) {
	p := c.page
	if side := First(doc, ".admin-sidebar"); side != nil {
		if h := First(side, ".sidebar-header"); h != nil {
			p.Brand = TextOf(First(h, "h2"))
			if img := First(h, "img"); img != nil {
				p.Logo = Attr(img, "src")
			}
		}
		for _, links := range All(side, ".sidebar-group-links") {
			g := NavGroup{}
			if d := Closest(links, "details"); d != nil {
				g.Label = TextOf(First(d, "summary"))
			}
			for _, a := range All(links, "a") {
				g.Items = append(g.Items, NavItem{Label: TextOf(a), Href: Attr(a, "href"), Icon: iconOf(a), Active: HasClass(a, "is-active")})
			}
			if len(g.Items) > 0 {
				p.Nav = append(p.Nav, g)
			}
		}
		Remove(side)
	}
	acct := Closest(First(doc, ".account-name"), ".account-dropdown")
	if acct != nil {
		p.Person = TextOf(First(acct, ".account-name"))
		if menu := First(acct, ".account-dropdown-menu"); menu != nil {
			p.Menu = c.Children(menu)
		}
		Remove(acct)
	} else {
		p.Public = len(p.Nav) == 0
	}
}

func iconOf(n *html.Node) string {
	u := First(n, "use")
	if u == nil {
		return ""
	}
	ref := Attr(u, "href")
	if ref == "" {
		ref = Attr(u, "xlink:href")
	}
	_, id, _ := strings.Cut(ref, "#")
	return strings.TrimPrefix(id, "fa-")
}

func (c *Compiler) dropped(n *html.Node) bool {
	for _, s := range alwaysDrop {
		if Match(n, s) {
			return true
		}
	}
	for _, s := range c.rules.Drop {
		if Match(n, s) {
			return true
		}
	}
	return false
}

// invisible is an element that waits for a script to show it.
func (c *Compiler) invisible(n *html.Node) bool {
	if !HasAttr(n, "hidden") && !HasClass(n, "hidden") && !HasClass(n, "d-none") && Attr(n, "aria-hidden") != "true" && !HasClass(n, "sr-only") {
		return false
	}
	for _, s := range c.rules.Show {
		if Match(n, s) {
			return false
		}
	}
	return true
}

type builder struct {
	c    *Compiler
	out  []*Node
	text *Node
	// help belongs to the field that comes next.
	help *Node
}

func (b *builder) flush() {
	if b.text == nil {
		return
	}
	t := b.text
	b.text = nil
	for len(t.Spans) > 0 && t.Spans[0].Icon == "" && strings.TrimSpace(t.Spans[0].Text) == "" && t.Spans[0].Time == "" {
		t.Spans = t.Spans[1:]
	}
	for len(t.Spans) > 0 {
		last := t.Spans[len(t.Spans)-1]
		if last.Icon != "" || strings.TrimSpace(last.Text) != "" || last.Time != "" {
			break
		}
		t.Spans = t.Spans[:len(t.Spans)-1]
	}
	if len(t.Spans) == 0 {
		return
	}
	t.Spans[0].Text = strings.TrimLeft(t.Spans[0].Text, " \n")
	l := len(t.Spans) - 1
	t.Spans[l].Text = strings.TrimRight(t.Spans[l].Text, " \n")
	b.put(t)
}

// put adds a finished node; a question mark goes to what it explains.
func (b *builder) put(n *Node) {
	if l := len(b.out); l > 0 && onlyHelp(n) {
		prev := b.out[l-1]
		if prev.T == Heading || prev.T == Text {
			prev.Spans = append(prev.Spans, n.Spans...)
			return
		}
		if (isField(prev) || prev.T == Fold) && prev.Label != "" && prev.Help == nil {
			prev.Help = n.Spans[0].Help
			return
		}
	}
	if b.help != nil && isField(n) {
		n.Help, b.help = b.help, nil
	}
	b.out = append(b.out, n)
}

func (b *builder) add(n ...*Node) {
	b.flush()
	for _, k := range n {
		b.put(k)
	}
}

// done ends the box and returns its nodes.
func (b *builder) done() []*Node {
	b.flush()
	if b.help != nil {
		b.out = append(b.out, &Node{T: Text, Spans: []Span{helpSpan(b.help)}})
		b.help = nil
	}
	return b.out
}

func helpSpan(k *Node) Span { return Span{Icon: k.Icon, Help: k} }

func (b *builder) span(s Span) {
	if b.text == nil {
		if s.Time == "" && s.Icon == "" && strings.TrimSpace(s.Text) == "" {
			return
		}
		b.text = &Node{T: Text}
	}
	if l := len(b.text.Spans); l > 0 && s.Time == "" && s.Icon == "" {
		prev := &b.text.Spans[l-1]
		if strings.HasPrefix(s.Text, " ") && (strings.HasSuffix(prev.Text, " ") || strings.HasSuffix(prev.Text, "\n")) {
			s.Text = s.Text[1:]
		}
		if s.Text == "" {
			return
		}
		x, y := *prev, s
		x.Text, y.Text = "", ""
		if x == y {
			prev.Text += s.Text
			return
		}
	}
	b.text.Spans = append(b.text.Spans, s)
}

// Children reads everything below n.
func (c *Compiler) Children(n *html.Node) []*Node {
	b := &builder{c: c}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		b.read(ch, Span{})
	}
	return b.done()
}

var spaces = regexp.MustCompile(`\s+`)

func (b *builder) inline(n *html.Node, look Span) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		b.read(ch, look)
	}
}

func (b *builder) read(n *html.Node, look Span) {
	c := b.c
	if n.Type == html.TextNode {
		look.Text = spaces.ReplaceAllString(n.Data, " ")
		b.span(look)
		return
	}
	if n.Type != html.ElementNode || c.dropped(n) {
		return
	}
	for _, r := range c.rules.Nodes {
		if Match(n, r.Sel) {
			b.add(r.Do(n, c)...)
			return
		}
	}
	if done := c.shared(b, n); done {
		return
	}
	if HasClass(n, "modal") || HasAttr(n, "popover") || Attr(n, "popovertargetaction") == "hide" || c.invisible(n) {
		return
	}
	switch n.Data {
	case "template", "head", "title", "colgroup", "option", "datalist", "canvas", "iframe":
		return
	case "br":
		look.Text = "\n"
		b.span(look)
	case "hr":
		b.add(&Node{T: Rule})
	case "h1", "h2", "h3", "h4", "h5", "h6", "legend":
		lvl := 3
		if len(n.Data) == 2 {
			lvl = int(n.Data[1] - '0')
		}
		for _, k := range c.Children(n) {
			if k.T == Text {
				k.T, k.Level = Heading, lvl
			}
			b.add(k)
		}
	case "p", "li", "dt", "dd", "blockquote", "figcaption":
		b.flush()
		if n.Data == "li" && c.entry(b, n) {
			return
		}
		kids := c.Children(n)
		if n.Data == "li" && len(kids) > 0 && kids[0].T == Text {
			kids[0].Spans = append([]Span{{Text: "• "}}, kids[0].Spans...)
		}
		if n.Data == "dt" || muted(n) {
			for _, k := range kids {
				if k.T == Text {
					for i := range k.Spans {
						k.Spans[i].Muted = true
					}
				}
			}
		}
		b.add(kids...)
	case "strong", "b", "th":
		look.Bold = true
		b.inline(n, look)
	case "small", "em", "i":
		look.Muted = look.Muted || n.Data == "small"
		b.inline(n, look)
	case "code", "kbd":
		look.Code = true
		b.inline(n, look)
	case "pre":
		b.add(&Node{T: Text, Spans: []Span{{Text: strings.TrimSpace(rawText(n)), Code: true}}})
	case "time":
		c.time(b, n, look)
	case "svg":
		if u := iconOf(n); u != "" {
			look.Icon = u
			b.span(look)
		}
	case "img":
		if src := Attr(n, "src"); src != "" {
			b.add(&Node{T: Image, Src: src, Label: Attr(n, "alt"), Kind: c.imageKind(n), Size: c.imageSize(n)})
		}
	case "video":
		if src := Attr(n, "src"); src != "" {
			b.add(videoOf(n, src))
		}
	case "progress", "meter":
		b.add(&Node{T: Progress, Value: Attr(n, "value"), Max: Attr(n, "max")})
	case "a":
		c.link(b, n, look)
	case "button":
		if k := c.button(n); k != nil {
			b.add(k)
		}
	case "table":
		b.add(c.table(n))
	case "details":
		if strings.Contains(Attr(n, "class"), "dropdown") {
			if k, ok := c.menu(n); ok {
				if k != nil {
					b.add(k)
				}
				return
			}
		}
		b.add(c.fold(n))
	case "form":
		if f := c.formNode(n); f != nil {
			b.add(f)
		}
	case "input", "select", "textarea":
		if k := c.field(n); k != nil {
			b.add(k)
		}
	case "label":
		c.label(b, n, look)
	case "span", "abbr", "u", "s", "mark", "sup", "sub", "output":
		c.span(b, n, look)
	default:
		c.block(b, n)
	}
}

// entry reads an entry of a list that the page lays out as a row, such as a person
// or a passkey, instead of as a line with a bullet.
func (c *Compiler) entry(b *builder, n *html.Node) bool {
	align, row := c.rowOf(n)
	if !row {
		return false
	}
	kids := c.row(align, c.Children(n))
	switch {
	case len(kids) == 0:
	case HasClass(n, "userkit-user"):
		b.add(&Node{T: Card, Children: kids})
	default:
		if HasClass(n, "auth-list-item") && len(b.out) > 0 {
			b.add(&Node{T: Rule})
		}
		b.add(kids...)
	}
	return true
}

// withoutClose leaves out the crosses that close a sheet, since the app draws one
// beside its title.
func withoutClose(list []*Node) []*Node {
	var out []*Node
	for _, n := range list {
		if n.T == Button && n.Kind == "icon" && n.Icon == "x" && n.Action != nil && n.Action.Do == Close {
			continue
		}
		if had := len(n.Children); had > 0 {
			n.Children = withoutClose(n.Children)
			if len(n.Children) == 0 && (n.T == Line || n.T == Group) {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}

// pager is the row of page numbers below a list.
func (c *Compiler) pager(n *html.Node) *Node {
	line := &Node{T: Line, Kind: "pager"}
	for _, x := range All(n, "a,.is-current") {
		k := &Node{T: Button, Kind: "page", Label: TextOf(x), Tone: "soft"}
		if x.Data == "a" {
			k.Action = &Action{Do: Go, Href: Attr(x, "href")}
			if k.Label == "" {
				k.Kind, k.Icon, k.Label = "icon", iconOf(x), labelOf(x)
			}
		} else {
			k.Tone, k.Disabled = "", true
		}
		line.Children = append(line.Children, k)
	}
	if s := First(n, ".pagination-summary"); s != nil {
		line.Children = append(line.Children, Muted(TextOf(s)))
	}
	return line
}

func rawText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(p *html.Node) {
		if p.Type == html.TextNode {
			b.WriteString(p.Data)
		}
		for k := p.FirstChild; k != nil; k = k.NextSibling {
			walk(k)
		}
	}
	walk(n)
	return b.String()
}

func muted(n *html.Node) bool {
	return HasClass(n, "opacity-70") || HasClass(n, "opacity-60") || HasClass(n, "opacity-50") || HasClass(n, "text-muted") || HasClass(n, "muted") || HasClass(n, "form-hint") || HasClass(n, "hint")
}

func (c *Compiler) imageKind(n *html.Node) string {
	if shape := c.imageShape(n); shape != "" {
		return shape
	}
	if c.imageSize(n) > 0 {
		return "small"
	}
	for _, k := range []string{"icon", "thumb", "avatar", "logo"} {
		if strings.Contains(Attr(n, "class"), k) {
			return "small"
		}
	}
	if w, err := strconv.Atoi(Attr(n, "width")); err == nil && w <= 96 || Closest(n, "td") != nil {
		return "small"
	}
	return ""
}

func (c *Compiler) time(b *builder, n *html.Node, look Span) {
	at := Attr(n, "datetime")
	if at == "" {
		at = Attr(n, "data-utc")
	}
	format := Attr(n, "data-local-time") + Attr(n, "data-local")
	if at == "" || !strings.Contains(at, "T") || format == "" {
		look.Text = TextOf(n)
		b.span(look)
		return
	}
	look.Text, look.Time = TextOf(n), at
	switch {
	case strings.Contains(format, "datetime"), strings.Contains(format, "full"):
		look.Form = "datetime"
	case strings.Contains(format, "date"):
		look.Form = "date"
	case strings.Contains(format, "time"):
		look.Form = "time"
	default:
		look.Form = "datetime"
	}
	b.span(look)
}

// portrait reads the pictures of a profile that account.ProfileMedia renders.
func (c *Compiler) portrait(n *html.Node) *Node {
	out := &Node{T: Portrait}
	for _, slot := range All(n, "[data-profile-image]") {
		var file *Node
		var remove *Action
		var forms []*Node
		WalkNodes(c.Children(slot), func(k *Node) bool {
			switch k.T {
			case Form:
				forms = append(forms, k)
			case File:
				file = k
			case Button:
				remove = k.Action
			}
			return true
		})
		if file == nil || len(forms) != 1 {
			c.unhandled(slot)
			continue
		}
		form := forms[0]
		form.Children = slices.DeleteFunc(form.Children, func(k *Node) bool { return k.T != Hidden })
		file.Kind, file.Action, file.Src = Attr(slot, "data-profile-image"), remove, ""
		file.Label = Attr(First(slot, "input"), "aria-label")
		if b := First(slot, ".profile-media-remove"); b != nil {
			file.Hint = Attr(b, "title")
		}
		if img := First(slot, "img"); img != nil {
			file.Src = Attr(img, "src")
		} else if i := First(slot, ".profile-media-initial"); i != nil {
			file.Placeholder = TextOf(i)
		}
		form.Children = append(form.Children, file)
		out.Children = append(out.Children, form)
	}
	return out
}

// toneOf reads the meaning of a colour from the shared class names.
func toneOf(n *html.Node) string {
	cl := " " + strings.ToLower(Attr(n, "class")) + " "
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(cl, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("danger", "error", "cancel", "badge-red", "failed", "refunded", "no-show", "no_show"):
		return "bad"
	case has("warning", "pending", "badge-yellow", "awaiting", "draft"):
		return "warn"
	case has("success", "paid", "active", "confirmed", "completed", "delivered", "badge-green", "online"):
		return "good"
	case has("secondary", "outline", "ghost"):
		return "soft"
	case has("info", "badge", "tag", "chip", "pill"):
		return "info"
	}
	return ""
}

func isBadge(n *html.Node) bool {
	for _, k := range strings.Fields(Attr(n, "class")) {
		if k == "badge" || strings.HasPrefix(k, "badge-") || k == "status-badge" || k == "pill" || k == "chip" || k == "tag" || strings.HasPrefix(k, "status-") && k != "status-col" || strings.HasSuffix(k, "-badge") {
			return true
		}
	}
	return false
}

func hasBlock(n *html.Node) bool {
	return First(n, "button,input,select,textarea,form,table,div,p,img,a,label,h2,h3,ul") != nil
}

func (c *Compiler) span(b *builder, n *html.Node, look Span) {
	if k := c.picked(n); k != nil {
		b.add(k)
		return
	}
	if isBadge(n) && !hasBlock(n) {
		if t := TextOf(n); t != "" {
			chip := c.chip(n, t)
			chip.Href = look.Href
			b.span(Span{Text: " "})
			b.span(chip)
			b.span(Span{Text: " "})
		}
		return
	}
	look.Muted = look.Muted || muted(n)
	b.inline(n, look)
}

func (c *Compiler) block(b *builder, n *html.Node) {
	b.flush()
	if isBadge(n) && !hasBlock(n) {
		if t := TextOf(n); t != "" {
			b.add(&Node{T: Text, Spans: []Span{c.chip(n, t)}})
		}
		return
	}
	if HasClass(n, "pagination") && First(n, ".pagination-num") != nil {
		b.add(c.pager(n))
		return
	}
	if HasClass(n, "profile-media") {
		b.add(c.portrait(n))
		return
	}
	if HasClass(n, "ui-tabs") {
		b.add(c.uiTabs(n))
		return
	}
	if HasClass(n, "seg-toggle") || HasClass(n, "tswitch") {
		b.add(c.Children(n)...)
		return
	}
	if HasClass(n, "table-container") {
		b.add(c.Children(n)...)
		return
	}
	kids := c.Children(n)
	if len(kids) == 0 {
		return
	}
	if muted(n) {
		for _, k := range kids {
			if k.T == Text {
				for i := range k.Spans {
					k.Spans[i].Muted = true
				}
			}
		}
	}
	switch {
	case HasClass(n, "alert") || strings.Contains(Attr(n, "class"), "alert-"):
		b.add(&Node{T: Alert, Tone: firstOf(toneOf(n), "info"), Children: kids})
	case HasClass(n, "card") || HasClass(n, "stat-card") || HasClass(n, "crud-section") || HasClass(n, "settings-section"):
		tone := ""
		if HasClass(n, "card-danger") || HasClass(n, "danger") {
			tone = "bad"
		}
		b.add(&Node{T: Card, ID: Attr(n, "id"), Tone: tone, Children: kids})
	default:
		if align, ok := c.rowOf(n); ok {
			kids = c.row(align, kids)
		} else if linksOnly(kids) && !isEl(n, "ul", "ol", "menu") {
			kids = []*Node{{T: Line, Children: kids}}
		}
		if _, inRow := c.rowOf(n.Parent); inRow && seen(kids) > 1 && besides(kids) {
			// One child of a row stays one, whatever it is made of.
			kids = []*Node{{T: Group, Children: kids}}
		}
		b.add(kids...)
	}
}

func firstOf(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func hasField(list []*Node) bool {
	found := false
	WalkNodes(list, func(n *Node) bool {
		switch n.T {
		case Input, Select, Radio, TextArea, File, Lookup, Switch, Repeat:
			found = true
		case Card, Table, Form:
			found = found || n.T != Form
		}
		return !found && n.T != Form
	})
	return found
}

func (c *Compiler) uiTabs(n *html.Node) *Node {
	out := &Node{T: Tabs, ID: Attr(n, "id")}
	active := ""
	for _, i := range All(n, "input.ui-tab-input") {
		if HasAttr(i, "checked") {
			active = Attr(i, "data-tab")
		}
	}
	panels := map[string]*html.Node{}
	if wrapEl := First(n, ".ui-tab-panels"); wrapEl != nil {
		for _, p := range All(wrapEl, "[data-tab],[data-tab-panel],[data-panel],[data-settings-tab-panel]") {
			key := firstOf(Attr(p, "data-tab"), Attr(p, "data-tab-panel"), Attr(p, "data-panel"), Attr(p, "data-settings-tab-panel"))
			if _, ok := panels[key]; !ok {
				panels[key] = p
			}
		}
	}
	list := First(n, ".ui-tab-list")
	if list == nil {
		return &Node{T: Group, Children: c.Children(n)}
	}
	for _, l := range All(list, "[data-tab]") {
		key := Attr(l, "data-tab")
		t := TabItem{Key: key, Label: TextOf(l), Active: key == active}
		if p := panels[key]; p != nil {
			t.Nodes = c.Children(p)
		}
		out.Tabs = append(out.Tabs, t)
	}
	return out
}

func (c *Compiler) fold(n *html.Node) *Node {
	out := &Node{T: Fold, Open: HasAttr(n, "open"), ID: Attr(n, "id")}
	sum := First(n, "summary")
	if sum != nil {
		if a := First(sum, "a[data-hint-body]"); a != nil {
			out.Help = hintOf(a)
			Remove(a)
		}
		out.Label = TextOf(sum)
		Remove(sum)
	}
	out.Children = c.Children(n)
	return out
}

func (c *Compiler) table(n *html.Node) *Node {
	out := &Node{T: Table, ID: Attr(n, "id")}
	if head := First(n, "thead"); head != nil {
		if tr := lastRow(head); tr != nil {
			for th := tr.FirstChild; th != nil; th = th.NextSibling {
				if isEl(th, "th", "td") {
					out.Cols = append(out.Cols, TextOf(th))
				}
			}
		}
	}
	for _, tr := range All(n, "tr") {
		if Closest(tr, "thead") != nil || Closest(tr, "table") != n || c.invisible(tr) {
			continue
		}
		row := TableRow{When: when(tr)}
		cells := 0
		allHead := true
		for td := tr.FirstChild; td != nil; td = td.NextSibling {
			if !isEl(td, "td", "th") {
				continue
			}
			cells++
			allHead = allHead && td.Data == "th"
			var kids []*Node
			if !c.invisible(td) {
				kids = c.Children(td)
			}
			row.Cells = append(row.Cells, kids)
			for span, _ := strconv.Atoi(Attr(td, "colspan")); span > 1 && len(out.Cols) > 0 && len(row.Cells) < len(out.Cols); span-- {
				if cells == 1 && td.NextSibling == nil {
					break
				}
				row.Cells = append(row.Cells, nil)
			}
		}
		if cells == 0 {
			continue
		}
		if allHead && len(out.Cols) == 0 && len(out.Rows) == 0 && cells > 1 {
			for _, k := range row.Cells {
				s := ""
				for _, x := range k {
					s += x.Plain()
				}
				out.Cols = append(out.Cols, s)
			}
			continue
		}
		if h := firstOf(Attr(tr, "data-href"), Attr(tr, "data-url")); h != "" {
			row.Action = linkAction(h, tr)
		} else {
			row.Action = c.rule(tr)
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

func lastRow(n *html.Node) *html.Node {
	all := All(n, "tr")
	if len(all) == 0 {
		return nil
	}
	return all[len(all)-1]
}

func linkAction(href string, n *html.Node) *Action {
	href = strings.TrimSpace(href)
	switch {
	case href == "" || href == "#" || strings.HasPrefix(strings.ToLower(href), "javascript:"):
		if Closest(n, ".modal") != nil {
			return &Action{Do: Close}
		}
		return nil
	case strings.HasPrefix(href, "#"):
		return &Action{Do: OpenKind, Target: href[1:]}
	case HasAttr(n, "download"):
		return &Action{Do: Download, Href: href, Name: Attr(n, "download")}
	case strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//"):
		return &Action{Do: Go, Href: href}
	case strings.HasPrefix(href, "?"):
		return &Action{Do: Go, Href: href}
	}
	if u, err := url.Parse(href); err == nil && u.Scheme != "" {
		return &Action{Do: Outside, Href: href}
	}
	return &Action{Do: Go, Href: href}
}

func (c *Compiler) rule(n *html.Node) *Action {
	for _, r := range c.rules.Buttons {
		if Match(n, r.Sel) {
			return r.Do(n)
		}
	}
	return nil
}

func (c *Compiler) ruled(n *html.Node) bool {
	for _, r := range c.rules.Buttons {
		if Match(n, r.Sel) {
			return true
		}
	}
	return false
}

func labelOf(n *html.Node) string {
	return firstOf(TextOf(n), Attr(n, "aria-label"), Attr(n, "title"), Attr(n, "value"))
}

func (c *Compiler) link(b *builder, n *html.Node, look Span) {
	if isHint(n) {
		b.span(helpSpan(hintOf(n)))
		return
	}
	var a *Action
	if c.ruled(n) {
		if a = c.rule(n); a == nil {
			return
		}
	} else if a = standard(n); a == nil {
		a = linkAction(Attr(n, "href"), n)
	}
	if a == nil {
		c.unhandled(n)
		return
	}
	text := TextOf(n)
	styled := strings.Contains(" "+Attr(n, "class"), " btn")
	inText := a.Do == OpenKind && len(a.Fill) == 0 && !styled && First(n, "svg") == nil
	if img := First(n, "img"); img != nil && text != "" && !styled && (a.Do == Go || inText) && smallKind(c.imageKind(img)) && onlyChip(n) != nil {
		b.add(&Node{T: Image, Src: Attr(img, "src"), Label: firstOf(Attr(img, "alt"), text), Kind: c.imageKind(img), Size: c.imageSize(img), Action: a})
		Remove(img)
	}
	button := styled || First(n, "img") != nil || text == "" || a.Do != Go && a.Do != Outside && !inText
	if !button && listed(n) && First(n, "div,h2,h3,p,table") == nil {
		k := &Node{T: Button, Kind: "link", Tone: "soft", Label: text, Icon: iconOf(n), Action: a}
		if HasClass(n, "active") || HasClass(n, "is-active") || HasAttr(n, "aria-current") {
			k.Tone = ""
		}
		b.add(k)
		return
	}
	if img := First(n, "img"); img != nil && text == "" && smallKind(c.imageKind(img)) && !strings.Contains(" "+Attr(n, "class"), " btn") {
		b.add(&Node{T: Image, Src: Attr(img, "src"), Label: firstOf(labelOf(n), Attr(img, "alt")), Kind: c.imageKind(img), Size: c.imageSize(img), Action: a})
		return
	}
	if !button && !hasBlock(n) {
		if chip := onlyChip(n); chip != nil {
			look = c.chip(chip, text)
		}
		look.Href, look.Text = a.Href, text
		if inText {
			look.Href = "#" + a.Target
		}
		b.span(look)
		return
	}
	if !button || First(n, "div,h2,h3,p,table") != nil {
		b.add(&Node{T: Card, Action: a, Children: c.Children(n)})
		return
	}
	k := &Node{T: Button, Label: labelOf(n), Icon: iconOf(n), Tone: buttonTone(n), Action: a, Kind: buttonKind(n)}
	if img := First(n, "img"); img != nil {
		k.Src = Attr(img, "src")
		k.Label = firstOf(k.Label, Attr(img, "alt"))
	}
	if HasClass(n, "disabled") || Attr(n, "aria-disabled") == "true" {
		k.Disabled = true
	}
	b.add(k)
}

func buttonTone(n *html.Node) string {
	cl := Attr(n, "class")
	switch {
	case strings.Contains(cl, "danger"):
		return "bad"
	case strings.Contains(cl, "secondary"), strings.Contains(cl, "outline"), strings.Contains(cl, "ghost"), strings.Contains(cl, "btn-link"):
		return "soft"
	case strings.Contains(cl, "success"):
		return "good"
	case strings.Contains(cl, "warning"):
		return "warn"
	}
	return ""
}

func buttonKind(n *html.Node) string {
	if shownText(n) == "" {
		return "icon"
	}
	return ""
}

// standard reads the controls that work the same in every product.
func standard(n *html.Node) *Action {
	if u := firstOf(Attr(n, "data-action-url"), Attr(n, "href")); HasAttr(n, "data-confirm-action") && u != "" && u[0] != '#' {
		return &Action{Do: Call, Method: strings.ToUpper(firstOf(Attr(n, "data-method"), "DELETE")), URL: u, Then: firstOf(Attr(n, "data-redirect"), "reload"),
			Confirm: firstOf(Attr(n, "data-confirm-message"), Attr(n, "title"), Attr(n, "aria-label"), TextOf(n)),
			Title:   Attr(n, "data-confirm-title"), Label: Attr(n, "data-confirm-button")}
	}
	if id := firstOf(Attr(n, "data-copy-from"), Attr(n, "data-copy-target")); id != "" {
		return &Action{Do: Copy, Target: strings.TrimPrefix(id, "#")}
	}
	if t := Attr(n, "data-copy"); t != "" {
		return &Action{Do: Copy, Text: t}
	}
	if id := Attr(n, "data-modal-open"); id != "" {
		return &Action{Do: OpenKind, Target: strings.TrimPrefix(id, "#")}
	}
	if HasAttr(n, "data-modal-close") || HasAttr(n, "data-close-modal") {
		return &Action{Do: Close}
	}
	if id := Attr(n, "data-generate-secret"); id != "" {
		return &Action{Do: Native, Target: "generate", Fill: map[string]string{"field": id, "length": firstOf(Attr(n, "data-length"), "32")}}
	}
	if HasAttr(n, "data-passkey-login") || HasAttr(n, "data-passkey-step") {
		return &Action{Do: Native, Target: "passkey", Fill: labelsOf(n)}
	}
	if Attr(n, "id") == "passkey-add" {
		return &Action{Do: Native, Target: "passkey-add", Fill: labelsOf(n)}
	}
	if HasAttr(n, "data-tg-login") || HasAttr(n, "data-tfa-telegram") {
		return &Action{Do: Native, Target: "telegram", Fill: labelsOf(n)}
	}
	if u := Attr(n, "data-forgot-send"); u != "" {
		fill := labelsOf(n)
		fill["send"] = u
		if from := Attr(n, "data-query-from"); from != "" {
			if i := strings.Index(from, "name="); i >= 0 {
				from = strings.Trim(strings.TrimSuffix(from[i+5:], "]"), `"'`)
			}
			fill["field"] = strings.TrimPrefix(from, "#")
		}
		return &Action{Do: Native, Target: "send-code", Fill: fill}
	}
	if HasAttr(n, "data-magic-trigger") {
		a := &Action{Do: Submit, Name: "action", Value: "magic"}
		if form := Closest(n, "form"); form != nil {
			if d := First(form, "[data-magic-confirm]"); d != nil {
				a.Title, a.Confirm, a.Label = TextOf(First(d, "h3")), TextOf(First(d, "p")), TextOf(First(d, "[data-magic-send]"))
			}
		}
		return a
	}
	if HasAttr(n, "data-demo-login") {
		return &Action{Do: Native, Target: "demo", Fill: map[string]string{"email": Attr(n, "data-demo-email"), "password": Attr(n, "data-demo-password")}}
	}
	if HasAttr(n, "data-print") || Attr(n, "id") == "receipt-print" {
		return &Action{Do: Native, Target: "print"}
	}
	return nil
}

func (c *Compiler) button(n *html.Node) *Node {
	k := &Node{T: Button, ID: Attr(n, "id"), Label: labelOf(n), Icon: iconOf(n), Tone: buttonTone(n), Kind: buttonKind(n), Disabled: HasAttr(n, "disabled")}
	if c.ruled(n) {
		if k.Action = c.rule(n); k.Action == nil {
			return nil
		}
		return k
	}
	if k.Action = standard(n); k.Action != nil {
		return k
	}
	kind := Attr(n, "type")
	inForm := Closest(n, "form") != nil || Attr(n, "form") != ""
	if kind == "button" || !inForm {
		c.unhandled(n)
		return nil
	}
	if kind == "reset" {
		return nil
	}
	k.FormID = Attr(n, "form")
	k.Action = &Action{Do: Submit, Name: Attr(n, "name"), Value: Attr(n, "value"), URL: Attr(n, "formaction"), Method: strings.ToUpper(Attr(n, "formmethod")), Loose: HasAttr(n, "formnovalidate"),
		Confirm: firstOf(Attr(n, "data-confirm"), Attr(n, "data-confirm-submit"))}
	if k.Icon == "check" {
		// A tick on a button that sends its form says save by itself.
		k.Kind = "icon"
	}
	return k
}

func (c *Compiler) unhandled(n *html.Node) {
	var b strings.Builder
	b.WriteString(n.Data)
	for _, a := range n.Attr {
		if a.Key == "id" {
			b.WriteString("#" + a.Val)
		} else if strings.HasPrefix(a.Key, "data-") {
			b.WriteString("[" + a.Key + "]")
		}
	}
	b.WriteString(" ." + strings.ReplaceAll(Attr(n, "class"), " ", ".") + " " + strconv.Quote(labelOf(n)))
	if m := Closest(n, ".modal"); m != nil {
		b.WriteString(" in #" + Attr(m, "id"))
	}
	c.page.Unhandled = append(c.page.Unhandled, b.String())
}

func (c *Compiler) formNode(n *html.Node) *Node {
	f := &Node{T: Form, ID: Attr(n, "id"), Method: strings.ToUpper(firstOf(Attr(n, "method"), "GET")), URL: firstOf(Attr(n, "action"), c.page.URL),
		Confirm: firstOf(Attr(n, "data-confirm-submit"), Attr(n, "data-confirm"))}
	if Attr(n, "enctype") == "multipart/form-data" {
		f.Enc = "multipart"
	}
	for _, k := range []string{"data-autosubmit-form", "data-autosubmit", "data-autosubmit-toggle", "data-autosave", "data-autosave-form", "data-auto", "data-auditlog-filter", "data-list-autosubmit"} {
		f.Auto = f.Auto || HasAttr(n, k)
	}
	if HasAttr(n, "data-verify") {
		f.Confirm = Attr(n, "data-verify")
		for _, name := range strings.Split(Attr(n, "data-verify-fields"), ",") {
			switch strings.TrimSpace(name) {
			case "":
			case "password":
				f.Verify = append(f.Verify, &Node{T: Input, Name: "password", Kind: "password", Label: Attr(n, "data-verify-label-password"), Required: true})
			default:
				f.Verify = append(f.Verify, &Node{T: Input, Name: "totp_code", Kind: "code", Label: Attr(n, "data-verify-label-code")})
			}
		}
	}
	if HasAttr(n, "data-tfa-confirm") {
		f.Proof = firstOf(Attr(n, "data-tfa-confirm"), "/2fa/confirm")
	}
	ruled := false
	for _, r := range c.rules.Forms {
		if Match(n, r.Sel) {
			r.Do(n, f)
			ruled = true
		}
	}
	if !ruled && !HasAttr(n, "action") && !HasAttr(n, "method") {
		c.page.Unhandled = append(c.page.Unhandled, "form#"+f.ID+" ."+strings.ReplaceAll(Attr(n, "class"), " ", "."))
	}
	old := c.form
	c.form = n
	kids := c.Children(n)
	if align, ok := c.rowOf(n); ok {
		kids = c.row(align, kids)
	}
	f.Children = append(f.Children, kids...)
	c.form = old
	if f.Proof != "" {
		// Another step may stand in for the code, which the server decides.
		WalkNodes(f.Children, func(k *Node) bool {
			if k.Name == "totp_code" {
				k.Required = false
			}
			return true
		})
	}
	if f.Method != "GET" && !f.Auto && !c.sent(n, f) {
		// A form without a button is sent by a script as soon as something changes.
		f.Auto = hasField(f.Children)
	}
	if f.Method == "GET" && len(f.Children) == 0 {
		return nil
	}
	return f
}

// sent reports whether a button sends the form.
func (c *Compiler) sent(n *html.Node, f *Node) bool {
	for _, b := range All(n, "button,input") {
		if k := Attr(b, "type"); b.Data == "button" && k != "button" && k != "reset" || b.Data == "input" && k == "submit" {
			return true
		}
	}
	if f.ID != "" {
		for _, b := range All(c.doc, "[form="+f.ID+"]") {
			if b.Data == "button" {
				return true
			}
		}
	}
	return false
}
