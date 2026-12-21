package sitekit

import (
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/CarlSinclair/csuit-libs/logger"
)

//go:embed editor.html sitekit.css
var assets embed.FS

type Editor struct {
	Path      string
	Registry  Registry
	Store     Store
	Languages func() []string
	LangName  func(code string) string
	Defaults  func(lang, section, field string) string
	UILang    func(r *http.Request) string
	CSRF      func(r *http.Request) template.HTML
	Render    func(w http.ResponseWriter, r *http.Request, title string, body template.HTML)
	Flash     func(w http.ResponseWriter, r *http.Request, kind, message string)
	Upload    func(file io.Reader, filename string) (string, error)
	IconsHref string
	FlagsHref string
	mu        sync.Mutex
}

type editField struct {
	Name, Label, Value, Placeholder, Kind string
	Upload                                bool
}

type editSection struct {
	Key, Label string
	Enabled    bool
	Fields     []editField
}

type editPage struct {
	Path, Lang, LangName, UILang                    string
	Languages                                       []editLang
	Sections                                        []editSection
	CSRF                                            template.HTML
	Title, LangLabel, SaveLabel, Hint, Icons, Flags string
	EnabledLabel, StatusKind, StatusText, CSSHref   string
}

type editLang struct {
	Code, Name string
	Current    bool
}

var editorTmpl = template.Must(template.ParseFS(assets, "editor.html"))

func (e *Editor) langs() []string {
	if e.Languages == nil {
		return Languages()
	}
	return e.Languages()
}

func (e *Editor) langName(code string) string {
	if e.LangName != nil {
		if n := e.LangName(code); n != "" {
			return n
		}
	}
	return strings.ToUpper(code)
}

func (e *Editor) pickLang(requested string) string {
	all := e.langs()
	for _, l := range all {
		if l == requested {
			return l
		}
	}
	if len(all) > 0 {
		return all[0]
	}
	return "en"
}

func (e *Editor) uiLang(r *http.Request) string {
	if e.UILang != nil {
		return e.UILang(r)
	}
	return "en"
}

func (e *Editor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == e.Path+"/sitekit.css" && r.Method == http.MethodGet:
		b, err := assets.ReadFile("sitekit.css")
		if err != nil {
			logger.Error("sitekit: read embedded stylesheet: %v", err)
			http.Error(w, "stylesheet unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(b)
	case r.URL.Path == e.Path && r.Method == http.MethodGet:
		e.show(w, r, "", "")
	case r.URL.Path == e.Path && r.Method == http.MethodPost:
		e.save(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (e *Editor) show(w http.ResponseWriter, r *http.Request, kind, msg string) {
	ui := e.uiLang(r)
	lang := e.pickLang(r.URL.Query().Get("lang"))
	if l := r.FormValue("lang"); l != "" && r.Method == http.MethodPost {
		lang = e.pickLang(l)
	}
	content, err := e.Store.Load()
	if err != nil {
		logger.Error("sitekit: load landing content for the editor: %v", err)
		kind, msg = "error", word(ui, "failed")
	}
	p := editPage{
		Path: e.Path, Lang: lang, LangName: e.langName(lang), UILang: ui, CSRF: e.csrf(r),
		Title: word(ui, "landing_page"), LangLabel: word(ui, "language"), SaveLabel: word(ui, "save"),
		Hint: word(ui, "hint"), EnabledLabel: word(ui, "enabled"), Icons: e.IconsHref, Flags: e.FlagsHref,
		StatusKind: kind, StatusText: msg, CSSHref: e.Path + "/sitekit.css",
	}
	for _, l := range e.langs() {
		p.Languages = append(p.Languages, editLang{Code: l, Name: e.langName(l), Current: l == lang})
	}
	for _, s := range e.Registry.Sections {
		es := editSection{Key: s.Key, Label: sectionLabel(ui, s.Key), Enabled: !content.Disabled[s.Key]}
		for _, f := range s.Fields {
			ph := ""
			if e.Defaults != nil {
				ph = e.Defaults(lang, s.Key, f.Key)
			}
			es.Fields = append(es.Fields, editField{
				Name: "f." + s.Key + "." + f.Key, Label: fieldLabel(ui, f.Key), Kind: f.Kind,
				Value: content.Get(lang, s.Key, f.Key), Placeholder: ph, Upload: e.Upload != nil,
			})
		}
		p.Sections = append(p.Sections, es)
	}
	var sb strings.Builder
	if err := editorTmpl.ExecuteTemplate(&sb, "editor.html", p); err != nil {
		logger.Error("sitekit: render editor: %v", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	if e.Render == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(sb.String()))
		return
	}
	e.Render(w, r, p.Title, template.HTML(sb.String()))
}

func (e *Editor) csrf(r *http.Request) template.HTML {
	if e.CSRF == nil {
		return ""
	}
	return e.CSRF(r)
}

func (e *Editor) save(w http.ResponseWriter, r *http.Request) {
	ui := e.uiLang(r)
	var perr error
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
		perr = r.ParseMultipartForm(12 << 20)
	} else {
		perr = r.ParseForm()
	}
	if err := perr; err != nil {
		logger.Error("sitekit: parse editor form: %v", err)
		e.finish(w, r, "error", word(ui, "failed"), "")
		return
	}
	lang := e.pickLang(r.FormValue("lang"))
	e.mu.Lock()
	defer e.mu.Unlock()
	content, err := e.Store.Load()
	if err != nil {
		logger.Error("sitekit: load landing content before saving lang=%s: %v", lang, err)
		e.finish(w, r, "error", word(ui, "failed"), lang)
		return
	}
	for _, s := range e.Registry.Sections {
		content.SetEnabled(s.Key, r.FormValue("on."+s.Key) != "")
		for _, f := range s.Fields {
			v := strings.TrimSpace(r.FormValue("f." + s.Key + "." + f.Key))
			if f.Kind == "image" && e.Upload != nil {
				if file, hdr, ferr := r.FormFile("u.f." + s.Key + "." + f.Key); ferr == nil {
					url, uerr := e.Upload(file, hdr.Filename)
					file.Close()
					if uerr != nil {
						logger.Error("sitekit: image upload section=%s field=%s lang=%s file=%q: %v", s.Key, f.Key, lang, hdr.Filename, uerr)
						e.finish(w, r, "error", fmt.Sprintf("%s: %s", word(ui, "failed"), fieldLabel(ui, f.Key)), lang)
						return
					}
					v = url
				} else if !errors.Is(ferr, http.ErrMissingFile) {
					logger.Error("sitekit: image upload read section=%s field=%s: %v", s.Key, f.Key, ferr)
					e.finish(w, r, "error", word(ui, "failed"), lang)
					return
				}
			}
			if err := validValue(f, v); err != nil {
				logger.Warn("sitekit: rejected landing value section=%s lang=%s: %v", s.Key, lang, err)
				e.finish(w, r, "error", fmt.Sprintf("%s: %s", word(ui, "invalid"), fieldLabel(ui, f.Key)), lang)
				return
			}
			content.Set(lang, s.Key, f.Key, v)
		}
	}
	if err := e.Store.Save(content); err != nil {
		logger.Error("sitekit: save landing content lang=%s: %v", lang, err)
		e.finish(w, r, "error", word(ui, "failed"), lang)
		return
	}
	e.finish(w, r, "success", word(ui, "saved"), lang)
}

func (e *Editor) finish(w http.ResponseWriter, r *http.Request, kind, msg, lang string) {
	if e.Flash != nil {
		e.Flash(w, r, kind, msg)
		target := e.Path
		if lang != "" {
			target += "?lang=" + lang
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	e.show(w, r, kind, msg)
}
