package faq

import (
	"bytes"
	"html/template"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/pages"
)

type Block struct {
	ID        string
	Title     string
	Items     []PlatformItem
	Err       string
	Empty     string
	SearchURL string
	ManageURL string
}

func Public(items []Item, lang string) []PlatformItem {
	var out []PlatformItem
	for _, f := range View(items, lang, false) {
		out = append(out, PlatformItem{Question: f.Question, Answer: f.Answer})
	}
	return out
}

func StaffBlock(lang string, items []PlatformItem, loadErr error, searchURL, manageURL string) Block {
	b := Block{ID: "staff-faq", Title: T(lang, "support_faq_staff_title"), Empty: T(lang, "support_faq_staff_none"), SearchURL: searchURL, ManageURL: manageURL, Items: items}
	if loadErr != nil {
		b.Err = T(lang, "support_faq_load_failed")
	}
	return b
}

func PlatformBlock(lang string, items []PlatformItem, loadErr error, searchURL string) Block {
	b := Block{ID: "platform-faq", Title: T(lang, "support_faq_platform_title"), Empty: T(lang, "support_faq_platform_none"), Items: items, SearchURL: searchURL}
	if loadErr != nil {
		b.Err = T(lang, "support_faq_platform_load_failed")
	}
	return b
}

type Contact struct {
	App         string
	Email       string
	TelegramURL string
	HelpdeskURL string
	Action      string
	CSRFName    string
	CSRF        string
	EmailNeeded bool
	NeedMessage bool
	Captcha     bool
	Script      string
	FormClass   string
	Name        string
	ReplyTo     string
	Honeypot    bool
}

type renderData struct {
	Lang    string
	Blocks  []Block
	Contact *Contact
	Intro   string
	Scripts bool
}

type blockData struct {
	Lang string
	B    Block
}

func safeLink(u string) template.URL {
	if strings.HasPrefix(u, "tg://") || strings.HasPrefix(u, "https://") {
		return template.URL(u)
	}
	return ""
}

type manageData struct {
	Lang     string
	Base     string
	CSRFName string
	CSRF     string
	Err      string
	Items    []Item
	ManageOptions
}

// ManageOptions shapes the card where staff edit the FAQ.
type ManageOptions struct {
	// Title replaces "Staff FAQ"; Hint is markup that follows it.
	Title string
	Hint  template.HTML
	// OnePath posts every form to base itself, told apart by the action field.
	OnePath bool
	// AnyLang asks for the language of a new entry and lists the entries of all of them.
	AnyLang bool
	// Audiences offers to keep an entry to staff.
	Audiences  bool
	MaxQ, MaxA int
}

var views = template.Must(template.New("faq").Funcs(template.FuncMap{
	"t":       T,
	"pair":    func(lang string, b Block) blockData { return blockData{Lang: lang, B: b} },
	"label":   pages.LanguageLabel,
	"suggest": pages.LanguageSuggestions,
	"link":    func(u string) template.URL { return safeLink(u) },
}).Parse(viewTemplates))

func render(name string, data any) template.HTML {
	var buf bytes.Buffer
	if err := views.ExecuteTemplate(&buf, name, data); err != nil {
		logger.Error("faq: render %s: %v", name, err)
		return ""
	}
	return template.HTML(buf.String())
}

func searchable(blocks []Block) bool {
	for _, b := range blocks {
		if len(b.Items) > 0 && b.SearchURL != "" {
			return true
		}
	}
	return false
}

func HelpHTML(lang string, blocks ...Block) template.HTML {
	return render("help", renderData{Lang: lang, Blocks: blocks, Scripts: searchable(blocks)})
}

func ContactHTML(lang string, c Contact, blocks ...Block) template.HTML {
	intro := ""
	if c.App != "" {
		intro = strings.ReplaceAll(T(lang, "contact_intro"), "{app}", c.App)
	}
	return render("contact", renderData{Lang: lang, Blocks: blocks, Contact: &c, Intro: intro, Scripts: searchable(blocks)})
}

func ChannelsHTML(lang string, ch Channels) template.HTML {
	return render("channelcard", renderData{Lang: lang, Contact: &Contact{Email: ch.Email, TelegramURL: ch.TelegramURL}})
}

func ManageHTML(lang, base, csrfName, csrf string, items []Item, loadErr error) template.HTML {
	return ManageWith(ManageOptions{}, lang, base, csrfName, csrf, items, loadErr)
}

// ManageWith is ManageHTML shaped by o.
func ManageWith(o ManageOptions, lang, base, csrfName, csrf string, items []Item, loadErr error) template.HTML {
	if o.Title == "" {
		o.Title = T(lang, "support_faq_staff_title")
	}
	if o.MaxQ <= 0 {
		o.MaxQ = MaxQuestion
	}
	if o.MaxA <= 0 {
		o.MaxA = MaxAnswer
	}
	if !o.AnyLang {
		items = View(items, lang, true)
	}
	d := manageData{Lang: lang, Base: base, CSRFName: csrfName, CSRF: csrf, Items: items, ManageOptions: o}
	if loadErr != nil {
		d.Err = T(lang, "support_faq_load_failed")
	}
	return render("manage", d)
}
