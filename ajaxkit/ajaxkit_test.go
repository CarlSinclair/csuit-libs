package ajaxkit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func run(h http.Handler, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/save", nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	Middleware(Options{})(h).ServeHTTP(w, r)
	return w
}

func TestRedirectBecomesLocation(t *testing.T) {
	w := run(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/done", http.StatusSeeOther) }), map[string]string{HeaderSwap: "1"})
	if w.Code != 200 || w.Header().Get(HeaderLocation) != "/done" {
		t.Fatalf("got %d %q", w.Code, w.Header().Get(HeaderLocation))
	}
}

func TestNonSwapPassesThrough(t *testing.T) {
	w := run(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/done", http.StatusSeeOther) }), nil)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("got %d", w.Code)
	}
}

func TestOffsiteRedirectBecomesExternalHeader(t *testing.T) {
	w := run(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/x", http.StatusSeeOther)
	}), map[string]string{HeaderSwap: "1"})
	if w.Code != http.StatusOK || w.Header().Get(HeaderLocation) != "" || w.Header().Get(HeaderExternal) != "https://evil.example/x" {
		t.Fatalf("got %d %q %q", w.Code, w.Header().Get(HeaderLocation), w.Header().Get(HeaderExternal))
	}
}

func TestJSONSuccessUsesReturn(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	w := run(h, map[string]string{HeaderSwap: "1", HeaderReturn: "/back?x=1"})
	if w.Header().Get(HeaderLocation) != "/back?x=1" || w.Header().Get(HeaderJSON) != "1" {
		t.Fatalf("got %q %q", w.Header().Get(HeaderLocation), w.Header().Get(HeaderJSON))
	}
}

func TestJSONErrorPassesThrough(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad"}`))
	})
	w := run(h, map[string]string{HeaderSwap: "1", HeaderReturn: "/back"})
	if w.Code != 400 || w.Header().Get(HeaderLocation) != "" {
		t.Fatalf("got %d", w.Code)
	}
}
