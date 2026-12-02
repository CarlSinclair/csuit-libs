package sitekit

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type memStore struct {
	c   Content
	err error
}

func (m *memStore) Load() (Content, error) { return m.c, nil }
func (m *memStore) Save(c Content) error {
	if m.err != nil {
		return m.err
	}
	m.c = c
	return nil
}

func newEditor(st Store) *Editor {
	return &Editor{
		Path: "/landing", Registry: Pick("hero", "faq"), Store: st,
		Languages: func() []string { return []string{"en", "pt"} },
		Defaults:  func(lang, s, f string) string { return "default-" + lang + "-" + s + "-" + f },
		IconsHref: "/static/icons.svg", FlagsHref: "/static/flags.svg",
	}
}

func post(e *Editor, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/landing", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	e.ServeHTTP(rr, req)
	return rr
}

func TestSavePerLanguageAndToggle(t *testing.T) {
	st := &memStore{}
	e := newEditor(st)
	post(e, url.Values{"lang": {"pt"}, "on.hero": {"1"}, "f.hero.title": {"Ola"}, "f.hero.image": {"/static/b.webp"}})
	post(e, url.Values{"lang": {"en"}, "on.hero": {"1"}, "f.hero.title": {"Hello"}})
	if st.c.Get("pt", "hero", "title") != "Ola" || st.c.Get("en", "hero", "title") != "Hello" {
		t.Fatalf("per-language values not kept: %+v", st.c)
	}
	if !st.c.Disabled["faq"] || st.c.Disabled["hero"] {
		t.Fatalf("toggle state wrong: %+v", st.c.Disabled)
	}
	v := NewView(st.c, "pt")
	if v.Text("hero", "title", "x") != "Ola" || v.Text("hero", "subtitle", "fallback") != "fallback" || v.On("faq") {
		t.Fatal("view does not apply overrides and defaults")
	}
	post(e, url.Values{"lang": {"pt"}, "on.hero": {"1"}, "on.faq": {"1"}, "f.hero.title": {""}})
	if st.c.Get("pt", "hero", "title") != "" || st.c.Get("en", "hero", "title") != "Hello" {
		t.Fatalf("clearing one language must not touch another: %+v", st.c)
	}
}

func TestRejectsUnsafeLinkAndKeepsStore(t *testing.T) {
	st := &memStore{}
	e := newEditor(st)
	rr := post(e, url.Values{"lang": {"en"}, "on.hero": {"1"}, "f.hero.primary_link": {"javascript:alert(1)"}})
	if len(st.c.Values) != 0 || !strings.Contains(rr.Body.String(), "sk-error") {
		t.Fatalf("unsafe link accepted: %d %s", len(st.c.Values), rr.Body.String())
	}
}

func TestStoreFailureIsSurfaced(t *testing.T) {
	st := &memStore{err: http.ErrAbortHandler}
	rr := post(newEditor(st), url.Values{"lang": {"en"}, "on.hero": {"1"}, "f.hero.title": {"x"}})
	if !strings.Contains(rr.Body.String(), "sk-error") {
		t.Fatalf("save failure not shown: %s", rr.Body.String())
	}
}

func TestEditorShowsPlaceholderNotValue(t *testing.T) {
	rr := httptest.NewRecorder()
	newEditor(&memStore{}).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/landing?lang=pt", nil))
	b := rr.Body.String()
	if !strings.Contains(b, `placeholder="default-pt-hero-title"`) || !strings.Contains(b, `href="/landing?lang=en"`) || !strings.Contains(b, "#translate") {
		t.Fatalf("editor page missing pieces: %s", b)
	}
}
