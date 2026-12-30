// Package appui gives a product's own app its pages as data. A page the server
// renders for the browser is read into a Page: headings, text, tables, forms and
// buttons, which the app draws with its own widgets. The browser and the app
// therefore always offer the same things to the same person, from one handler.
//
// What a page does with scripts is not in its markup, so each product describes
// those controls with Rules, or serves a Page it builds itself.
package appui

import "strings"

const (
	// ContentType is what the app asks for and what a Page is sent as.
	ContentType = "application/vnd.app-page+json"
)

type Page struct {
	Title  string     `json:"title"`
	URL    string     `json:"url"`
	CSRF   string     `json:"csrf,omitempty"`
	Lang   string     `json:"lang,omitempty"`
	RTL    bool       `json:"rtl,omitempty"`
	Zone   string     `json:"zone,omitempty"`
	Flash  *Flash     `json:"flash,omitempty"`
	Nav    []NavGroup `json:"nav,omitempty"`
	Brand  string     `json:"brand,omitempty"`
	Logo   string     `json:"logo,omitempty"`
	Person string     `json:"person,omitempty"`
	Menu   []*Node    `json:"menu,omitempty"`
	Bell   *Node      `json:"bell,omitempty"`
	// Push is where the app registers the phone for notifications.
	Push   *Push            `json:"push,omitempty"`
	Nodes  []*Node          `json:"nodes"`
	Sheets map[string]Sheet `json:"sheets,omitempty"`
	// Refresh asks the app to load the page again after this many seconds.
	// A page over another is loaded from its own URL while it is open.
	Refresh int `json:"refresh,omitempty"`
	// Open is the sheet to open with the page.
	Open string `json:"open,omitempty"`
	// Alert plays the phone's notification sound with the page.
	Alert bool `json:"alert,omitempty"`
	// Public marks a page of someone who is not signed in.
	Public bool `json:"public,omitempty"`
	// Center puts the buttons of a sign-in page in the middle.
	Center bool `json:"center,omitempty"`
	// Top stands above the page in place of its title.
	Top *Top `json:"top,omitempty"`
	// NoDrawer leaves out the drawer with Nav, whose entries can still be pinned.
	NoDrawer bool `json:"nodrawer,omitempty"`
	// Over opens the page over the one shown, which stays.
	Over bool `json:"over,omitempty"`
	// Head is what a page over another has for a name when it is more than Title, and
	// Tools the icon buttons below the one that closes it.
	Head  []Span  `json:"head,omitempty"`
	Tools []*Node `json:"tools,omitempty"`
	// Go leads to a page of the site instead of showing anything.
	Go string `json:"go,omitempty"`
	// Set only puts values in the fields on the screen, by name or id, and Default
	// in those of them that are empty. Nothing else on the screen changes.
	Set     map[string]string `json:"set,omitempty"`
	Default map[string]string `json:"init,omitempty"`
	// Native names a screen the app draws itself, fed by Data.
	Native string         `json:"native,omitempty"`
	Data   map[string]any `json:"data,omitempty"`

	// Unhandled lists the script-driven controls no rule describes.
	Unhandled []string `json:"-"`
}

type Push struct {
	Prefix string `json:"prefix"`
	// Test is a form address that sends a test, with Field=push.
	Test  string `json:"test,omitempty"`
	Field string `json:"field,omitempty"`
}

type Flash struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type NavGroup struct {
	Label string    `json:"label,omitempty"`
	Items []NavItem `json:"items"`
}

type NavItem struct {
	Label  string `json:"label"`
	Href   string `json:"href"`
	Icon   string `json:"icon,omitempty"`
	Active bool   `json:"active,omitempty"`
}

// Sheet is what opens over the page: a detail, a form or a help text.
type Sheet struct {
	Title string  `json:"title,omitempty"`
	Help  *Node   `json:"help,omitempty"`
	Nodes []*Node `json:"nodes"`
}

// Node types.
const (
	Heading = "heading"
	Text    = "text"
	// Button of the Kind "icon" shows only its icon, and "chip" is an entry of a
	// list whose Action takes it out.
	Button = "button"
	// Image of the Kind "small" stands beside text, "round" is that cropped to a circle,
	// and "cover" is a banner as wide as its box.
	Image = "image"
	Card  = "card"
	// Line is children side by side, wrapping. The Kind "title" is the page's name
	// with its buttons, and the Kind "strip" one row that scrolls sideways.
	Line   = "line"
	Group  = "group"
	Alert  = "alert"
	Table  = "table"
	Tabs   = "tabs"
	Fold   = "fold" // a heading that opens and closes
	Form   = "form"
	Input  = "input"
	Select = "select"
	// Radio is choices side by side, of which Multiple allows several. The Kind "strip"
	// is one row that scrolls sideways and "grid" buttons of one width.
	Radio    = "radio"
	Switch   = "switch"
	Check    = "check" // the Kind "pick" is not shown: holding its table row down ticks it
	TextArea = "textarea"
	// File shows at Src the picture it replaces. In a Portrait its Kind is "banner" or
	// "photo", it has the buttons on the picture, and Action removes the picture.
	File     = "file"
	Hidden   = "hidden"
	Lookup   = "lookup" // type to search, pick a result
	Repeat   = "repeat" // rows of fields that can be added and removed
	Progress = "progress"
	Rule     = "rule"
	Video    = "video"
	Menu     = "menu"      // a button that opens its children as a menu
	Captcha  = "captcha"   // the puzzle served below URL
	Count    = "countdown" // Label with the time left of Value seconds in place of %s
	// Frame is nodes loaded from URL, on their own. With a FormID the fields of that
	// form, which stands before it, are the query, and it loads again as they change.
	// The Kind "more" is a button that puts the nodes in its place. A page with
	// Refresh is loaded again after that time for as long as it is on the screen.
	Frame   = "frame"
	Total   = "total"   // an amount that follows the choices in its form, from Data
	APIKeys = "apikeys" // the keys and webhooks kept at URL
	Map     = "map"     // a street map with the pins of Data
	// Portrait is the banner of a profile with the photo over its edge, each a form
	// with one File.
	Portrait = "portrait"
	// Picks floats over a page while a box of the Kind "pick" named Value is ticked:
	// its children and a button called Label that ticks every one.
	Picks = "picks"
)

// Top is the product's logo and name with the switch for the dark colours, and
// below them a field that opens Search with what is typed as q.
type Top struct {
	Search string `json:"search,omitempty"`
	Label  string `json:"label,omitempty"`
}

type Node struct {
	T     string `json:"t"`
	ID    string `json:"id,omitempty"`
	Level int    `json:"level,omitempty"`
	Spans []Span `json:"s,omitempty"`
	Tone  string `json:"tone,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Src   string `json:"src,omitempty"`
	Align string `json:"align,omitempty"` // of a Line: "", "center", "end" or "between"
	// Size is the height of a small picture.
	Size int `json:"size,omitempty"`
	// Help is the button with the kind "hint" that explains a field or a Fold.
	Help     *Node   `json:"help,omitempty"`
	Children []*Node `json:"c,omitempty"`

	Cols []string   `json:"cols,omitempty"`
	Rows []TableRow `json:"rows,omitempty"`
	Tabs []TabItem  `json:"tabs,omitempty"`
	// Items are the rows of a Repeat; Children is the row it adds, in which
	// {Name} stands for a name of its own. Label is the add button, Max the most
	// rows, and the Kind "sort" lets the rows be moved.
	Items [][]*Node `json:"items,omitempty"`
	Open  bool      `json:"open,omitempty"`

	// Forms and fields.
	Method string `json:"method,omitempty"`
	URL    string `json:"url,omitempty"`
	// Enc is "", "multipart" or "json". In JSON a dot in a name leads into an object,
	// objects whose names are all rows of a Repeat become a list, and an ending gives
	// the type: ":int", ":num", ":cents", ":bool" or ":json", with "?" left out when empty.
	// ":minus" is the number below zero, ":cents/60" the part a minute has of an hour's
	// price, ":not" the opposite of ":bool", and "[]:csv" one text with commas.
	Enc         string   `json:"enc,omitempty"`
	Auto        bool     `json:"auto,omitempty"`
	Confirm     string   `json:"confirm,omitempty"`
	FormID      string   `json:"form,omitempty"`
	Then        string   `json:"then,omitempty"`  // as in Action, for a form answered with JSON
	After       *Action  `json:"after,omitempty"` // a function of the app run with that answer
	Done        string   `json:"done,omitempty"`  // as in Action
	Name        string   `json:"name,omitempty"`
	Value       string   `json:"value,omitempty"`
	Label       string   `json:"label,omitempty"`
	Hint        string   `json:"hint,omitempty"`
	Placeholder string   `json:"ph,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	Required    bool     `json:"req,omitempty"`
	Disabled    bool     `json:"off,omitempty"`
	ReadOnly    bool     `json:"ro,omitempty"`
	Checked     bool     `json:"on,omitempty"`
	Multiple    bool     `json:"multi,omitempty"`
	Min         string   `json:"min,omitempty"`
	Max         string   `json:"max,omitempty"`
	Step        string   `json:"step,omitempty"`
	MaxLen      int      `json:"maxlen,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Accept      string   `json:"accept,omitempty"`
	Options     []Option `json:"opts,omitempty"`
	Find        *Find    `json:"find,omitempty"`
	When        *When    `json:"when,omitempty"`

	Action *Action `json:"do,omitempty"`
	// Verify is asked for right before a form is sent, and sent with it.
	Verify []*Node `json:"verify,omitempty"`
	// Proof is where the account's second steps are given before a form is sent.
	Proof string `json:"proof,omitempty"`
	// Else is what a box sends while it is not ticked.
	Else string `json:"else,omitempty"`
	// Data is what a part drawn by the app itself works with.
	Data map[string]any `json:"data,omitempty"`
	// Labels are texts a screen part drawn by the app needs.
	Labels map[string]string `json:"labels,omitempty"`
}

type TableRow struct {
	Cells  [][]*Node `json:"cells"`
	Action *Action   `json:"do,omitempty"`
	When   *When     `json:"when,omitempty"`
}

type TabItem struct {
	Key    string  `json:"key,omitempty"`
	Label  string  `json:"label"`
	Nodes  []*Node `json:"c,omitempty"`
	Href   string  `json:"href,omitempty"`
	Active bool    `json:"active,omitempty"`
}

type Option struct {
	Value string `json:"v"`
	Text  string `json:"x"`
	On    bool   `json:"on,omitempty"`
	Off   bool   `json:"off,omitempty"`
	Group string `json:"g,omitempty"`
	Hint  string `json:"h,omitempty"`
	// Time is written after Text as in Span, in the form Form.
	Time string `json:"d,omitempty"`
	Form string `json:"f,omitempty"`
}

// Span is a piece of text with one look.
type Span struct {
	Text  string `json:"x,omitempty"`
	Bold  bool   `json:"b,omitempty"`
	Muted bool   `json:"m,omitempty"`
	Code  bool   `json:"c,omitempty"`
	Tone  string `json:"k,omitempty"` // a badge when set
	// Color is what a badge is filled with instead of the colour of its Tone, and Ink
	// that of its text, which the app chooses itself when it is empty.
	Color string `json:"bg,omitempty"`
	Ink   string `json:"fg,omitempty"`
	Href  string `json:"h,omitempty"`
	Icon  string `json:"i,omitempty"`
	// Help is the text a question mark in the line opens.
	Help *Node `json:"q,omitempty"`
	// Time is an RFC 3339 time the app writes in the phone's zone and language.
	Time string `json:"d,omitempty"`
	Form string `json:"f,omitempty"` // date, time, datetime
}

// When shows a node, and sends its fields, only while the field of the same page
// with that name or id has one of the values. A box that is not ticked has the value "".
type When struct {
	Field  string   `json:"field"`
	Values []string `json:"in"`
	Not    bool     `json:"not,omitempty"`
	// Keep only hides: the fields are sent all the same.
	Keep bool `json:"keep,omitempty"`
}

// Find is where a Lookup searches. Every result is an object in the list at
// Path of the answer; the other fields name its members.
type Find struct {
	URL   string            `json:"url"`
	Param string            `json:"param"`
	Path  string            `json:"path,omitempty"`
	Value string            `json:"value"`
	Label string            `json:"label"`
	Sub   string            `json:"sub,omitempty"`
	Min   int               `json:"min,omitempty"`
	Fill  map[string]string `json:"fill,omitempty"` // other field: member
}

// Action kinds.
const (
	Go       = "go"       // open Href
	OpenKind = "open"     // open the sheet Target, putting Fill in its fields
	Close    = "close"    // close the sheet
	Submit   = "submit"   // send the form, with Name=Value and URL when set
	Call     = "call"     // send Body to URL and then do Then
	Copy     = "copy"     // Text, or the value of the field with id Target
	Download = "download" // save and open the file at Href, as Name when Href is the file itself
	Outside  = "outside"  // open Href in the phone's browser or its own app
	Native   = "native"   // run the app's function Target with Fill
	Fill     = "fill"     // close the sheet and put Fill in the page's fields
	Reload   = "reload"
	Dismiss  = "dismiss"
	Back     = "back" // leave the page
)

type Action struct {
	Do      string            `json:"do"`
	Href    string            `json:"href,omitempty"`
	Target  string            `json:"target,omitempty"`
	Fill    map[string]string `json:"fill,omitempty"`
	Method  string            `json:"method,omitempty"`
	URL     string            `json:"url,omitempty"`
	Enc     string            `json:"enc,omitempty"`
	Body    map[string]any    `json:"body,omitempty"`
	Name    string            `json:"name,omitempty"`
	Value   string            `json:"value,omitempty"`
	Text    string            `json:"text,omitempty"`
	Title   string            `json:"title,omitempty"`
	Label   string            `json:"label,omitempty"`
	Confirm string            `json:"confirm,omitempty"`
	Then    string            `json:"then,omitempty"` // "reload", "back", "stay" or a path to open
	// Done is said once a change is made, unless the answer brings a text of its own.
	Done string `json:"done,omitempty"`
	// Loose sends a form without checking its fields first.
	Loose bool `json:"loose,omitempty"`
}

// Txt is a plain text node.
func Txt(s string) *Node { return &Node{T: Text, Spans: []Span{{Text: s}}} }

// Head is a heading node.
func Head(level int, s string) *Node {
	return &Node{T: Heading, Level: level, Spans: []Span{{Text: s}}}
}

// Btn is a button node.
func Btn(label, tone string, a *Action) *Node {
	return &Node{T: Button, Label: label, Tone: tone, Action: a}
}

// Plain is the text of a node's spans.
func (n *Node) Plain() string {
	var b strings.Builder
	for _, s := range n.Spans {
		b.WriteString(s.Text)
	}
	return strings.TrimSpace(b.String())
}

// Walk visits the page's nodes, sheets included, until f returns false for a node's children.
func (p *Page) Walk(f func(*Node) bool) {
	WalkNodes(p.Nodes, f)
	for _, s := range p.Sheets {
		WalkNodes(s.Nodes, f)
	}
}

func WalkNodes(list []*Node, f func(*Node) bool) {
	for _, n := range list {
		if n == nil || !f(n) {
			continue
		}
		WalkNodes(n.Children, f)
		for _, r := range n.Rows {
			for _, c := range r.Cells {
				WalkNodes(c, f)
			}
		}
		for _, i := range n.Items {
			WalkNodes(i, f)
		}
		for _, t := range n.Tabs {
			WalkNodes(t.Nodes, f)
		}
	}
}
