package authkit

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestDenyAnswersScriptRequestsWith401AndPagesWithRedirect(t *testing.T) {
	page := httptest.NewRecorder()
	Deny(page, httptest.NewRequest(http.MethodGet, "/orders", nil), "/auth")
	if page.Code != http.StatusSeeOther || page.Header().Get("Location") != "/auth" {
		t.Fatalf("page: status=%d location=%q, want 303 /auth", page.Code, page.Header().Get("Location"))
	}
	for name, mod := range map[string]func(*http.Request){
		"xhr":   func(r *http.Request) { r.Header.Set("X-Requested-With", "XMLHttpRequest") },
		"fetch": func(r *http.Request) { r.Header.Set("Sec-Fetch-Dest", "empty") },
		"json":  func(r *http.Request) { r.Header.Set("Accept", "application/json") },
	} {
		req := httptest.NewRequest(http.MethodPost, "/orders", nil)
		mod(req)
		rec := httptest.NewRecorder()
		Deny(rec, req, "/auth")
		if rec.Code != http.StatusUnauthorized || rec.Header().Get(SessionEndedHeader) != "1" {
			t.Fatalf("%s: status=%d header=%q, want 401 and the session-ended header", name, rec.Code, rec.Header().Get(SessionEndedHeader))
		}
		if !strings.Contains(rec.Body.String(), `"reauth":true`) {
			t.Fatalf("%s: body %q lacks reauth flag", name, rec.Body.String())
		}
	}
}

func TestReauthRejectionsAreReportedAndNeverStartASession(t *testing.T) {
	cases := []struct {
		name, key string
		status    int
	}{
		{"wrong password", "invalid_credentials", http.StatusUnauthorized},
		{"disabled", "account_disabled", http.StatusForbidden},
		{"throttled", "rate_limited", http.StatusTooManyRequests},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := &Reauth{Verify: func(*http.Request, string, string) (int64, string, error) { return 0, tc.key, nil }}
			form := url.Values{"email": {"a@b.c"}, "password": {"x"}}
			req := httptest.NewRequest(http.MethodPost, "/reauth", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.key) {
				t.Fatalf("status=%d body=%q, want %d with %q", rec.Code, rec.Body.String(), tc.status, tc.key)
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Fatal("a rejected reauth must not set a cookie")
			}
		})
	}
}

func TestReauthCheckFailureIsASystemError(t *testing.T) {
	h := &Reauth{Verify: func(*http.Request, string, string) (int64, string, error) { return 0, "", http.ErrAbortHandler }}
	form := url.Values{"email": {"a@b.c"}, "password": {"x"}}
	req := httptest.NewRequest(http.MethodPost, "/reauth", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "system_error") {
		t.Fatalf("status=%d body=%q, want 500 system_error", rec.Code, rec.Body.String())
	}
}

func TestReauthRejectsGet(t *testing.T) {
	h := &Reauth{}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reauth", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d, want 405", rec.Code)
	}
}
