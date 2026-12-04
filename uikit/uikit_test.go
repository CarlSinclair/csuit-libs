package uikit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesTokens(t *testing.T) {
	rr := httptest.NewRecorder()
	Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, Prefix+"ui-tokens.css", nil))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "--primary-color") {
		t.Fatalf("tokens not served: %d", rr.Code)
	}
	etag := rr.Header().Get("ETag")
	req := httptest.NewRequest(http.MethodGet, Prefix+"ui-tokens.css", nil)
	req.Header.Set("If-None-Match", etag)
	rr = httptest.NewRecorder()
	Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusNotModified {
		t.Fatalf("etag not honoured: %d", rr.Code)
	}
}

func TestHandlerRejectsUnknownAndWrongMethod(t *testing.T) {
	rr := httptest.NewRecorder()
	Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, Prefix+"nope.css", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("unknown asset: %d", rr.Code)
	}
	rr = httptest.NewRecorder()
	Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodPost, Prefix+"ui-tokens.css", nil))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post allowed: %d", rr.Code)
	}
}

func TestShellSubmitRunsAfterPageHandlers(t *testing.T) {
	b, err := files.ReadFile("ui-shell.js")
	if err != nil {
		t.Fatalf("read ui-shell.js: %v", err)
	}
	if !strings.Contains(string(b), "window.addEventListener('submit'") {
		t.Error("shell submit handler must run on window so document-level confirm and validation handlers can cancel first")
	}
}

func TestShellShowsPlainTextErrors(t *testing.T) {
	b, err := files.ReadFile("ui-shell.js")
	if err != nil {
		t.Fatalf("read ui-shell.js: %v", err)
	}
	if !strings.Contains(string(b), "ct.indexOf('text/plain') >= 0") {
		t.Error("shell must surface short text/plain error bodies as toasts")
	}
}
