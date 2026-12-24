package pages

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/auditlog"
	"github.com/CarlSinclair/csuit-libs/logger"
)

//go:embed editor.html
var editorHTML string

// AdminOptions wires the editor's POST handler to a product.
type AdminOptions struct {
	Store Store
	// Back is where every action returns to (the settings page showing the editor).
	Back string
	// Actor names who made the change, for the page's updated-by.
	Actor func(r *http.Request) string
	// Flash stores a one-shot message; key is one of the legal_msg_* or legal_err_* keys.
	Flash func(w http.ResponseWriter, r *http.Request, kind, key string)
	// Changed runs after a successful write (cache purge, sitemap).
	Changed func()
	// Audit records an action; optional.
	Audit func(r *http.Request, action string, pageID int)
}

// Post handles the add, save and delete actions of the editor.
func Post(o AdminOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Redirect(w, r, o.Back, http.StatusSeeOther)
			return
		}
		back := func(kind, key string) {
			if o.Flash != nil {
				o.Flash(w, r, kind, key)
			}
			http.Redirect(w, r, o.Back, http.StatusSeeOther)
		}
		if err := r.ParseForm(); err != nil {
			logger.Warn("pages: form not parsed: %v", err)
			back("error", "legal_err_generic")
			return
		}
		actor := ""
		if o.Actor != nil {
			actor = o.Actor(r)
		}
		auditlog.Observe(r, "legal pages", o.Store.auditSnap)
		res := ApplyAction(o.Store, r.FormValue, actor)
		if !res.Handled {
			http.Redirect(w, r, o.Back, http.StatusSeeOther)
			return
		}
		if !res.Success {
			back("error", res.Key)
			return
		}
		if o.Changed != nil {
			o.Changed()
		}
		if o.Audit != nil {
			o.Audit(r, res.Action, res.PageID)
		}
		back("success", res.Key)
	}
}

func (s Store) auditSnap(context.Context) (map[string]any, error) {
	list, err := s.ListPages()
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, p := range list {
		page := "page_" + strconv.Itoa(p.ID) + "."
		out[page+"enabled"], out[page+"show_updated"] = p.Enabled, p.ShowUpdated
		for _, v := range p.Variants {
			if !v.Exists {
				continue
			}
			k := page + v.Lang + "."
			out[k+"slug"], out[k+"title"], out[k+"body"], out[k+"enabled"] = v.Slug, v.Title, v.Body, v.Enabled
		}
	}
	return out, nil
}

// SlugCheck answers the editor's inline "is this slug free" question.
func SlugCheck(store Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("slug")))
		pid := 0
		if raw := strings.TrimSpace(r.URL.Query().Get("page_id")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				logger.Warn("pages: slug check with invalid page_id %q: %v", raw, err)
				http.Error(w, "invalid page_id", http.StatusBadRequest)
				return
			}
			pid = n
		}
		avail := false
		if slug != "" && SlugRe.MatchString(slug) {
			inUse, err := store.SlugInUse(slug, pid)
			if err != nil {
				logger.Error("pages: slug check for %q failed: %v", slug, err)
			}
			avail = err == nil && !inUse
		}
		writeJSONBody(w, map[string]any{"available": avail})
	}
}

// LangResolve previews how a typed language name will be stored.
func LangResolve(viewerLang func(r *http.Request) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code, resolved := NormalizeLang(r.URL.Query().Get("q"))
		label := ""
		if code != "" {
			label = LanguageLabel(code, viewerLang(r))
		}
		writeJSONBody(w, map[string]any{"code": code, "label": label, "resolved": resolved})
	}
}

func writeJSONBody(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logger.Warn("pages: JSON reply not delivered: %v", err)
	}
}

// EditorOptions shapes the editor card.
type EditorOptions struct {
	Store Store
	// T returns the translation of a key, or "" when unknown.
	T func(key string) string
	// IconHref returns the sprite href of an icon name ("plus").
	IconHref func(name string) string
	// Lang is the viewer's language, for language names.
	Lang                          string
	PostURL, CheckURL, ResolveURL string
	CSRFName, CSRFValue           string
}

type editorView struct {
	Pages                         []Page
	LangSuggestions               []string
	PostURL, CheckURL, ResolveURL string
	CSRFName, CSRFValue           string
}

// Editor renders the legal pages card.
func Editor(o EditorOptions) template.HTML {
	pages, err := o.Store.ListPages()
	if err != nil {
		logger.Error("pages: editor could not list pages: %v", err)
	}
	t := func(key string) string {
		if o.T != nil {
			if v := o.T(key); v != "" && v != key {
				return v
			}
		}
		return key
	}
	icon := func(name string) string {
		if o.IconHref == nil {
			return "#fa-" + name
		}
		return o.IconHref(name)
	}
	tpl, err := template.New("legal-editor").Funcs(template.FuncMap{
		"t":        t,
		"icon":     icon,
		"langName": func(code string) string { return LanguageLabel(code, o.Lang) },
	}).Parse(editorHTML)
	if err != nil {
		logger.Error("pages: editor template invalid: %v", err)
		return ""
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, editorView{Pages: pages, LangSuggestions: LanguageSuggestions(o.Lang), PostURL: o.PostURL, CheckURL: o.CheckURL, ResolveURL: o.ResolveURL, CSRFName: o.CSRFName, CSRFValue: o.CSRFValue}); err != nil {
		logger.Error("pages: editor render failed: %v", err)
		return ""
	}
	return template.HTML(buf.String())
}

// PageView is what a public legal page template renders.
type PageView struct {
	Title       string
	BodyHTML    template.HTML
	Lang        string
	UpdatedAt   string
	ShowUpdated bool
	Alternates  []Alt
	JSONLD      template.JS
}

// Prepare resolves language preference and builds the view for a public page.
// It returns false when it already redirected to another language version.
func Prepare(w http.ResponseWriter, r *http.Request, res Resolved, resolve func(string) (Resolved, bool), activeLang string) (PageView, bool) {
	if pl := r.URL.Query().Get("page_lang"); pl != "" {
		for _, a := range res.Alternates {
			if a.Lang == pl && a.Slug != "" {
				http.Redirect(w, r, "/"+url.PathEscape(a.Slug)+"?pick=1", http.StatusSeeOther)
				return PageView{}, false
			}
		}
	}
	if r.URL.Query().Get("pick") != "1" && resolve != nil {
		res = PreferLang(res, activeLang, resolve)
	}
	proto := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" {
		proto = "http"
	}
	doc := map[string]any{"@context": "https://schema.org", "@type": "WebPage", "name": res.Title, "url": proto + "://" + r.Host + r.URL.Path}
	if res.Lang != "" {
		doc["inLanguage"] = res.Lang
	}
	ld, err := json.Marshal(doc)
	if err != nil {
		logger.Error("pages: JSON-LD for page %d failed: %v", res.PageID, err)
	}
	return PageView{Title: res.Title, BodyHTML: SafeHTML(res.Body), Lang: res.Lang, UpdatedAt: res.UpdatedAt, ShowUpdated: res.ShowUpdated, Alternates: res.Alternates, JSONLD: template.JS(ld)}, true
}
