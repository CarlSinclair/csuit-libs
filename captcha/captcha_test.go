package captcha

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type redirect struct{ to *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(req)
}

func pointAt(t *testing.T, srv *httptest.Server) {
	t.Helper()
	u, _ := url.Parse(srv.URL)
	t.Cleanup(SetTransport(redirect{u}))
}

func TestInactiveFailsClosed(t *testing.T) {
	UseKey(func() string { return "" })
	if Active() || Solved("x") {
		t.Fatal("an unconfigured client reported success")
	}
	if ok, expired := Verify("x", "", "", "1.1.1.1", true); ok || !expired {
		t.Fatal("verify passed without a hosted service")
	}
	rr := httptest.NewRecorder()
	NewHandler(rr, httptest.NewRequest("GET", "/api/captcha/new", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("relay without config returned %d", rr.Code)
	}
}

func TestRelayAndSolvedCheck(t *testing.T) {
	var gotKey, gotIP, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotIP, gotPath = r.Header.Get("X-Captcha-Key"), r.Header.Get("X-Captcha-Client-IP"), r.URL.Path
		if r.URL.Path == "/api/captcha/check" {
			_, _ = w.Write([]byte(`{"solved":true}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"abc"}`))
	}))
	defer srv.Close()
	pointAt(t, srv)
	UseKey(func() string { return "k1" })
	ClientIP = func(*http.Request) string { return "9.9.9.9" }
	rr := httptest.NewRecorder()
	NewHandler(rr, httptest.NewRequest("GET", "/api/captcha/new", nil))
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "abc") || gotKey != "k1" || gotIP != "9.9.9.9" || gotPath != "/api/widget/captcha/new" {
		t.Fatalf("relay: code=%d body=%q key=%q ip=%q path=%q", rr.Code, rr.Body.String(), gotKey, gotIP, gotPath)
	}
	if !Solved("abc") || gotPath != "/api/captcha/check" {
		t.Fatal("solved check did not reach the hosted check endpoint")
	}
}

func TestRejectedKeyFailsClosed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	pointAt(t, srv)
	UseKey(func() string { return "bad" })
	rr := httptest.NewRecorder()
	VerifyHandler(rr, httptest.NewRequest("POST", "/api/captcha/verify", strings.NewReader("")))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("rejected license key returned %d", rr.Code)
	}
	if Solved("x") {
		t.Fatal("a rejected key still reported solved")
	}
}
