package csrfkit

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func guard(sid *string) *Guard {
	g := &Guard{Secret: strings.Repeat("s", 40)}
	if sid != nil {
		g.SessionID = func(*http.Request) string { return *sid }
	}
	g.Exempt = func(r *http.Request) bool { return r.URL.Path == "/hook" }
	return g
}

func serve(g *Guard, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	g.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(Token(r))) })).ServeHTTP(rec, req)
	return rec
}

func TestAnonymousFlow(t *testing.T) {
	g := guard(nil)
	rec := serve(g, httptest.NewRequest("GET", "http://a.test/", nil))
	tok := rec.Header().Get(HeaderName)
	cookies := rec.Result().Cookies()
	if tok == "" || len(cookies) != 1 || cookies[0].Name != CookieName || !cookies[0].HttpOnly {
		t.Fatalf("tok=%q cookies=%v", tok, cookies)
	}
	post := func(h string, c *http.Cookie, origin string) int {
		req := httptest.NewRequest("POST", "http://a.test/x", strings.NewReader(""))
		if h != "" {
			req.Header.Set(HeaderName, h)
		}
		if c != nil {
			req.AddCookie(c)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		return serve(g, req).Code
	}
	if c := post(tok, cookies[0], "http://a.test"); c != 200 {
		t.Fatalf("valid: %d", c)
	}
	if c := post("", cookies[0], ""); c != 403 {
		t.Fatalf("missing token: %d", c)
	}
	if c := post("bad", cookies[0], ""); c != 403 {
		t.Fatalf("bad token: %d", c)
	}
	if c := post(tok, cookies[0], "http://evil.test"); c != 403 {
		t.Fatalf("foreign origin: %d", c)
	}
	other := &http.Cookie{Name: CookieName, Value: strings.Repeat("a", 32)}
	if c := post(tok, other, ""); c != 403 {
		t.Fatalf("token from another browser: %d", c)
	}
}

func TestFormFieldAndExempt(t *testing.T) {
	g := guard(nil)
	rec := serve(g, httptest.NewRequest("GET", "http://a.test/", nil))
	tok, ck := rec.Header().Get(HeaderName), rec.Result().Cookies()[0]
	form := url.Values{FieldName: {tok}}
	req := httptest.NewRequest("POST", "http://a.test/x", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(ck)
	if rec := serve(g, req); rec.Code != 200 {
		t.Fatalf("form field: %d", rec.Code)
	}
	if rec := serve(g, httptest.NewRequest("POST", "http://a.test/hook", nil)); rec.Code != 200 {
		t.Fatalf("exempt: %d", rec.Code)
	}
}

func TestSessionBound(t *testing.T) {
	sid := ""
	g := guard(&sid)
	anon := serve(g, httptest.NewRequest("GET", "http://a.test/", nil)).Header().Get(HeaderName)
	sid = "S1"
	rec := serve(g, httptest.NewRequest("GET", "http://a.test/", nil))
	t1 := rec.Header().Get(HeaderName)
	if t1 == anon {
		t.Fatal("token must change at sign-in")
	}
	req := httptest.NewRequest("POST", "http://a.test/x", nil)
	req.Header.Set(HeaderName, t1)
	req.Header.Set("Accept", "application/json")
	if rec := serve(g, req); rec.Code != 200 {
		t.Fatalf("session token: %d", rec.Code)
	}
	sid = "S2"
	rec = serve(g, req)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"csrf"`) {
		t.Fatalf("other session: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("POST", "http://a.test/x", nil)
	req.Header.Set(HeaderName, t1)
	req.Header.Set("Sec-Fetch-Site", "same-site")
	sid = "S1"
	if rec := serve(g, req); rec.Code != 403 {
		t.Fatalf("same-site fetch: %d", rec.Code)
	}
}

func TestCheck(t *testing.T) {
	if (&Guard{Secret: "short"}).Check() == nil {
		t.Fatal("short secret must fail")
	}
}

func TestSIDFromCookies(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzaWQiOiJhYmMxMjMifQ.sig"
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: "access", Value: jwt})
	if got := SIDFromCookies("missing", "access")(req); got != "abc123" {
		t.Fatalf("sid %q", got)
	}
	if got := SIDFromCookies("nope")(req); got != "" {
		t.Fatalf("sid %q", got)
	}
}

func TestOpaqueOrigin(t *testing.T) {
	g := guard(nil)
	rec := serve(g, httptest.NewRequest("GET", "http://a.test/", nil))
	tok := rec.Header().Get(HeaderName)
	c := rec.Result().Cookies()[0]
	post := func(origin, site string) int {
		req := httptest.NewRequest("POST", "http://a.test/x", strings.NewReader(""))
		req.Header.Set(HeaderName, tok)
		req.AddCookie(c)
		req.Header.Set("Origin", origin)
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		return serve(g, req).Code
	}
	if got := post("null", "same-origin"); got != 200 {
		t.Errorf("null origin with same-origin fetch metadata (no-referrer form post): got %d, want 200", got)
	}
	if got := post("null", ""); got != 403 {
		t.Errorf("null origin without fetch metadata: got %d, want 403", got)
	}
	if got := post("null", "cross-site"); got != 403 {
		t.Errorf("null origin cross-site: got %d, want 403", got)
	}
	if got := post("http://evil.test", "same-origin"); got != 403 {
		t.Errorf("foreign origin: got %d, want 403", got)
	}
}
