package httpkit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNoStoreErrors(t *testing.T) {
	h := NoStoreErrors(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cached" {
			w.Header().Set("Cache-Control", "public, max-age=300")
			if _, err := w.Write([]byte("ok")); err != nil {
				t.Error(err)
			}
			return
		}
		http.NotFound(w, r)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/missing", nil))
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("404 Cache-Control = %q, want no-store", cc)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/cached", nil))
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=300" {
		t.Errorf("200 Cache-Control = %q, want unchanged", cc)
	}
}
