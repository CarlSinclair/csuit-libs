package seokit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func opts(public, closed bool) Options {
	return Options{
		Base:     func() string { return "https://x.test" },
		Public:   func(*http.Request) bool { return public },
		Closed:   func() bool { return closed },
		Disallow: []string{"/admin/"},
		Paths:    func() ([]string, error) { return []string{"/", "/a&b", "/", "/c"}, nil },
	}
}

func get(h http.HandlerFunc) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest("GET", "/", nil))
	return rec
}

func TestRobots(t *testing.T) {
	if b := get(Robots(opts(true, false))).Body.String(); !strings.Contains(b, "Disallow: /admin/") || !strings.Contains(b, "Sitemap: https://x.test/sitemap.xml") {
		t.Fatalf("open robots: %q", b)
	}
	for _, o := range []Options{opts(false, false), opts(true, true)} {
		if b := get(Robots(o)).Body.String(); b != "User-agent: *\nDisallow: /\n" {
			t.Fatalf("closed robots: %q", b)
		}
	}
}

func TestSitemap(t *testing.T) {
	rec := get(Sitemap(opts(true, false)))
	b := rec.Body.String()
	if strings.Count(b, "<url>") != 3 || !strings.Contains(b, "a&amp;b") {
		t.Fatalf("sitemap: %q", b)
	}
	if get(Sitemap(opts(false, false))).Code != 404 || get(Sitemap(opts(true, true))).Code != 404 {
		t.Fatal("closed sitemap must 404")
	}
}
