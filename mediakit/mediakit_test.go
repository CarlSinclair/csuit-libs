package mediakit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func testKit() fstest.MapFS {
	return fstest.MapFS{
		"en/kit.md":            {Data: []byte("# Kit")},
		"en/desktop/home.png":  {Data: []byte("x")},
		"en/mobile/home.png":   {Data: []byte("x")},
		"pt/desktop/app/a.png": {Data: []byte("x")},
	}
}

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestIndexAndFiles(t *testing.T) {
	h := Handler(testKit(), "CShop")
	rec := get(h, "/media/")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/media/en/desktop/home.png") {
		t.Fatalf("index: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Robots-Tag") == "" {
		t.Fatal("missing noindex header")
	}
	if rec := get(h, "/media/?lang=pt"); !strings.Contains(rec.Body.String(), "/media/pt/desktop/app/a.png") {
		t.Fatalf("pt index: %s", rec.Body.String())
	}
	if rec := get(h, "/media/en/desktop/home.png"); rec.Code != 200 {
		t.Fatalf("file: %d", rec.Code)
	}
	if rec := get(h, "/media/en/desktop"); rec.Code != 404 {
		t.Fatalf("directory must not list: %d", rec.Code)
	}
	if rec := get(h, "/media/_/kit.css"); rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("css: %d", rec.Code)
	}
	if rec := get(h, "/media/../secret"); rec.Code == 200 {
		t.Fatal("traversal served")
	}
}
