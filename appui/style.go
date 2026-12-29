package appui

import (
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/uikit"
	"golang.org/x/net/html"
)

// Style is what the app takes from a style sheet: which boxes lay their children
// side by side and which pictures are small.
type Style struct {
	rows   map[string]string // class: how the row is justified
	stacks map[string]bool
	images map[string]int    // class of a picture or of the box around it: height
	shapes map[string]string // class of a picture or of the box around it: "round" or "cover"
	badges map[string]string // class: the tone of what fills it
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	oneClass   = regexp.MustCompile(`^(?:\.[\w-]+)+$`)
	pictureIn  = regexp.MustCompile(`^((?:\.[\w-]+)+)\s+img$`)
	pixels     = regexp.MustCompile(`^(\d+)px$`)
)

// smallImage is the tallest picture that stands beside text and not on its own.
const smallImage = 120

// ReadStyle reads the rules outside @media, which are those for every screen.
func ReadStyle(sheets ...[]byte) *Style {
	s := &Style{rows: map[string]string{}, stacks: map[string]bool{}, images: map[string]int{}, shapes: map[string]string{}, badges: map[string]string{}}
	for _, b := range sheets {
		s.read(cssComment.ReplaceAllString(string(b), ""))
	}
	return s
}

func (s *Style) read(css string) {
	for css != "" {
		at := strings.IndexByte(css, '{')
		if at < 0 {
			return
		}
		sel := css[:at]
		if i := strings.LastIndexByte(sel, ';'); i >= 0 {
			sel = sel[i+1:]
		}
		sel = strings.TrimSpace(sel)
		end, depth := at+1, 1
		for ; end < len(css) && depth > 0; end++ {
			switch css[end] {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		if depth > 0 {
			return
		}
		if !strings.HasPrefix(sel, "@") {
			s.rule(sel, css[at+1:end-1])
		}
		css = css[end:]
	}
}

func (s *Style) rule(sel, body string) {
	set := map[string]string{}
	for _, d := range strings.Split(body, ";") {
		if k, v, ok := strings.Cut(d, ":"); ok {
			set[strings.TrimSpace(k)] = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "!important"))
		}
	}
	tall := 0
	for _, k := range []string{"height", "max-height"} {
		if m := pixels.FindStringSubmatch(set[k]); m != nil {
			if v, err := strconv.Atoi(m[1]); err == nil && v <= smallImage {
				tall = v
			}
		}
	}
	shape := shapeOf(set)
	for _, one := range strings.Split(sel, ",") {
		one = strings.TrimSpace(one)
		if m := pictureIn.FindStringSubmatch(one); m != nil {
			if class := sameClass(m[1]); class != "" {
				if tall > 0 {
					s.images[class] = tall
				}
				if shape != "" {
					s.shapes[class] = shape
				}
			}
			continue
		}
		if !oneClass.MatchString(one) {
			continue
		}
		if tone := badgeTone(firstOf(set["background"], set["background-color"])); tone != "" {
			s.badges[one[strings.LastIndexByte(one, '.')+1:]] = tone
		}
		class := sameClass(one)
		if class == "" {
			if two := strings.Split(one[1:], "."); tall > 0 && len(two) == 2 {
				s.images[two[0]+"."+two[1]] = tall
			}
			continue
		}
		if tall > 0 {
			s.images[class] = tall
		}
		if shape != "" {
			s.shapes[class] = shape
		}
		if d := set["display"]; d == "flex" || d == "inline-flex" {
			s.rows[class] = set["justify-content"]
		}
		if strings.HasPrefix(set["flex-direction"], "column") {
			s.stacks[class] = true
		}
	}
}

// shapeOf is how a rule crops the picture it is for: to a circle, or to a banner
// as wide as the page.
func shapeOf(set map[string]string) string {
	if set["object-fit"] != "cover" {
		return ""
	}
	if r := set["border-radius"]; r == "50%" || r == "999px" {
		return "round"
	}
	if set["width"] == "100%" && (set["max-height"] != "" || set["aspect-ratio"] != "") {
		return "cover"
	}
	return ""
}

// sameClass is the class of a selector that names only one, however often.
func sameClass(sel string) string {
	parts := strings.Split(sel[1:], ".")
	for _, p := range parts {
		if p != parts[0] {
			return ""
		}
	}
	return parts[0]
}

var sharedStyle = sync.OnceValue(func() *Style { return ReadStyle(uikit.CSS()) })

func (c *Compiler) styles() []*Style {
	if c.rules.Style == nil {
		return []*Style{sharedStyle()}
	}
	return []*Style{c.rules.Style, sharedStyle()}
}

// rowOf reports whether a box lays its children side by side, and where they go.
func (c *Compiler) rowOf(n *html.Node) (align string, row bool) {
	if n == nil || n.Type != html.ElementNode {
		return "", false
	}
	classes := strings.Fields(Attr(n, "class"))
	justify := ""
	for _, k := range classes {
		if k == "flex-col" || k == "flex-column" {
			return "", false
		}
		if k == "flex" || k == "btn-group" || k == "actions" || k == "row-actions" || k == "form-actions" || k == "modal-footer" || k == "modal-header" {
			row = true
		}
		if strings.HasPrefix(k, "flex-between") {
			row, justify = true, "space-between"
		}
		for _, s := range c.styles() {
			if s.stacks[k] {
				return "", false
			}
			if j, ok := s.rows[k]; ok {
				row = true
				justify = firstOf(j, justify)
			}
		}
	}
	if !row {
		return "", false
	}
	switch justify {
	case "space-between":
		return "between", true
	case "center":
		return "center", true
	case "flex-end", "end":
		return "end", true
	}
	return "", true
}

// imageSize is the height a small picture has on the page, or 0.
func (c *Compiler) imageSize(n *html.Node) int {
	if v, err := strconv.Atoi(Attr(n, "height")); err == nil && v > 0 && v <= smallImage {
		return v
	}
	for _, s := range c.styles() {
		for _, el := range []*html.Node{n, n.Parent} {
			if el == nil {
				continue
			}
			classes := strings.Fields(Attr(el, "class"))
			for _, a := range classes {
				for _, b := range classes {
					if v := s.images[a+"."+b]; v > 0 {
						return v
					}
				}
			}
			for _, k := range classes {
				if v := s.images[k]; v > 0 {
					return v
				}
			}
		}
	}
	return 0
}

func (c *Compiler) imageShape(n *html.Node) string {
	for _, s := range c.styles() {
		for _, el := range []*html.Node{n, n.Parent} {
			if el == nil {
				continue
			}
			for _, k := range strings.Fields(Attr(el, "class")) {
				if v := s.shapes[k]; v != "" {
					return v
				}
			}
		}
	}
	return ""
}

func smallKind(kind string) bool { return kind == "small" || kind == "round" }

// besides reports whether the nodes may stand side by side: fields, buttons and
// short texts do, whatever needs the whole width does not.
func besides(list []*Node) bool {
	for _, n := range list {
		switch n.T {
		case Text, Heading, Button, Menu, Input, Select, Radio, Switch, Check, File, Hidden, Lookup, Rule, Count:
		case Image:
			if !smallKind(n.Kind) {
				return false
			}
		case Line, Group:
			if !besides(n.Children) {
				return false
			}
		case Form:
			if seen(n.Children) > 2 || !besides(n.Children) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func seen(list []*Node) int {
	count := 0
	for _, n := range list {
		if n.T != Hidden {
			count++
		}
	}
	return count
}

// row puts the nodes of a box side by side when they fit there.
func (c *Compiler) row(align string, kids []*Node) []*Node {
	if seen(kids) < 2 || !besides(kids) {
		return kids
	}
	k := &Node{T: Line, Align: align}
	var out []*Node
	for _, n := range kids {
		if n.T == Hidden {
			out = append(out, n)
		} else {
			k.Children = append(k.Children, n)
		}
	}
	if c.filters(k.Children) {
		k.Kind = "strip"
	}
	return append(out, k)
}

// filters reports whether the buttons only show the same page in another way.
func (c *Compiler) filters(list []*Node) bool {
	here, _, _ := strings.Cut(c.page.URL, "?")
	for _, n := range list {
		if n.T != Button || n.Label == "" || n.Kind == "icon" || n.Action == nil || n.Action.Do != Go {
			return false
		}
		if to, _, _ := strings.Cut(n.Action.Href, "?"); to != "" && to != here {
			return false
		}
	}
	return len(list) > 2
}

// listed reports whether a link is one entry of a list of links and not a word
// in a text.
func listed(n *html.Node) bool {
	p := n.Parent
	if p == nil || isEl(p, "h1", "h2", "h3", "h4", "h5", "h6", "span", "strong", "b", "small", "em", "i", "label", "summary", "button") {
		return false
	}
	if strings.Contains(Attr(p, "class"), "dropdown-menu") {
		return true
	}
	links, others := 0, 0
	for ch := p.FirstChild; ch != nil; ch = ch.NextSibling {
		switch {
		case ch.Type == html.TextNode:
			if strings.Trim(ch.Data, " \t\r\n |·•/-–—,") != "" {
				return false
			}
		case isEl(ch, "a"):
			links++
		case ch.Type == html.ElementNode:
			others++
		}
	}
	return links > 1 || links == 1 && others == 0 && p.Data == "li"
}

// linksOnly reports whether the nodes are the entries of one list of links.
func linksOnly(list []*Node) bool {
	for _, n := range list {
		if n.T != Button || n.Kind != "link" {
			return false
		}
	}
	return len(list) > 1
}

func isHint(n *html.Node) bool { return n.Data == "a" && (HasAttr(n, "data-hint-body") || isOffer(n)) }

// isOffer is a question mark that explains a module with a page of its own, which
// opens over the one shown.
func isOffer(n *html.Node) bool {
	return n.Data == "a" && HasClass(n, "module-hint") && strings.HasPrefix(Attr(n, "href"), "/upgrade?")
}

// videoOf is a video, of which the Kind "loop" plays in its place without sound.
func videoOf(n *html.Node, src string) *Node {
	k := &Node{T: Video, Src: src, Value: Attr(n, "poster")}
	if HasAttr(n, "autoplay") {
		k.Kind = "loop"
	}
	return k
}

func hintOf(n *html.Node) *Node {
	k := &Node{T: Button, Kind: "hint", Icon: "question-mark", Label: firstOf(Attr(n, "data-hint-title"), Attr(n, "aria-label")), Hint: Attr(n, "data-hint-body"), Src: Attr(n, "data-hint-video"), URL: Attr(n, "data-hint-link")}
	if isOffer(n) {
		k.URL = Attr(n, "href")
		return k
	}
	if k.Src != "" {
		k.Children = append(k.Children, &Node{T: Video, Kind: "loop", Src: k.Src, Value: Attr(n, "data-hint-poster")})
	}
	for _, src := range strings.Fields(Attr(n, "data-hint-images")) {
		k.Children = append(k.Children, &Node{T: Image, Src: src})
	}
	if text := Attr(n, "data-hint-link-label"); k.URL != "" && text != "" {
		k.Children = append(k.Children, &Node{T: Button, Label: text, Action: linkAction(k.URL, n)})
	}
	return k
}

func isField(n *Node) bool {
	switch n.T {
	case Input, Select, Radio, Switch, Check, TextArea, File, Lookup:
		return true
	}
	return false
}

// onlyHelp is a text that is nothing but question marks.
func onlyHelp(n *Node) bool {
	if n.T != Text {
		return false
	}
	for _, s := range n.Spans {
		if s.Help == nil && strings.TrimSpace(s.Text) != "" || s.Help == nil && s.Icon != "" {
			return false
		}
	}
	return len(n.Spans) > 0
}

// StyleOf reads a product's style sheets from its files.
func StyleOf(files fs.FS, names ...string) *Style {
	var sheets [][]byte
	for _, name := range names {
		b, err := fs.ReadFile(files, name)
		if err != nil {
			logger.Error("appui: read the style sheet %s: %v", name, err)
			continue
		}
		sheets = append(sheets, append(b, '\n'))
	}
	return ReadStyle(sheets...)
}
