package demolock

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuard(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	demo := true
	g := &Guard{App: "t", IsDemo: func() bool { return demo }, Prefixes: []string{"/settings"}}
	h := g.Middleware(ok)
	do := func(method, path string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if c := do("GET", "/settings/backup", nil).Code; c != 204 {
		t.Fatalf("GET must pass, got %d", c)
	}
	if c := do("POST", "/links", nil).Code; c != 204 {
		t.Fatalf("other path must pass, got %d", c)
	}
	if c := do("POST", "/settingsx", nil).Code; c != 204 {
		t.Fatalf("prefix must match whole segments, got %d", c)
	}
	if c := do("POST", "/settings/backup", map[string]string{"Accept": "application/json"}).Code; c != 403 {
		t.Fatalf("json write must be refused, got %d", c)
	}
	w := do("POST", "/settings/backup", map[string]string{"Referer": "http://example.com/settings/backup"})
	if w.Code != 303 || w.Header().Get("Location") != "/settings/backup" {
		t.Fatalf("form write must redirect back, got %d %q", w.Code, w.Header().Get("Location"))
	}
	if do("POST", "/settings/backup", map[string]string{"Referer": "http://evil.test/x"}).Header().Get("Location") != "/" {
		t.Fatal("foreign referer must fall back to /")
	}
	demo = false
	if c := do("POST", "/settings/backup", nil).Code; c != 204 {
		t.Fatalf("non-demo must pass, got %d", c)
	}
}
