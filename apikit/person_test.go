package apikit

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func personRegistry(p *Person, perr error) (*http.ServeMux, *[]map[string]any) {
	audits := &[]map[string]any{}
	a := New(Config{
		Store:   &fakeStore{keys: map[string]*Key{HashToken("good"): {ID: 1, Scopes: []string{"orders:read", "orders:write"}}}},
		Enabled: func() bool { return false },
		OnWrite: func(k *Key, _ *http.Request, d map[string]any) {
			d["person"] = k.PersonID()
			*audits = append(*audits, d)
		},
	})
	a.AcceptApp(func(http.ResponseWriter, *http.Request) (*Person, error) { return p, perr })
	mux := http.NewServeMux()
	reg := a.NewRegistry(func(m, path string, h http.Handler) { mux.Handle(m+" "+path, h) })
	done := func(w http.ResponseWriter, _ *http.Request, _ *Key) { w.WriteHeader(http.StatusNoContent) }
	reg.Handle(Op{Method: "GET", Path: "/api/v1/orders", Scope: "orders:read"}, done)
	reg.Handle(Op{Method: "POST", Path: "/api/v1/orders", Scope: "orders:write"}, done)
	reg.HandlePerson("POST", "/api/v1/orders/close", "orders:write", done)
	reg.HandleMe()
	return mux, audits
}

func appCall(h http.Handler, method, path string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAppSession(t *testing.T) {
	staff := &Person{ID: 7, Name: "Ana", Scopes: []string{"orders:read"}}
	owner := &Person{ID: 8, Name: "Bia", Scopes: []string{"orders:write"}}
	cases := []struct {
		name    string
		person  *Person
		err     error
		method  string
		path    string
		headers []string
		want    int
	}{
		{"works while the paid API is off", staff, nil, "GET", "/api/v1/orders", []string{AppHeader, "1"}, 204},
		{"needs the app header", staff, nil, "GET", "/api/v1/orders", nil, 403},
		{"signed out", nil, nil, "GET", "/api/v1/orders", []string{AppHeader, "1"}, 401},
		{"session store down", nil, errors.New("down"), "GET", "/api/v1/orders", []string{AppHeader, "1"}, 500},
		{"role without the scope", staff, nil, "POST", "/api/v1/orders", []string{AppHeader, "1"}, 403},
		{"role with the scope", owner, nil, "POST", "/api/v1/orders", []string{AppHeader, "1"}, 204},
		{"another site's origin", owner, nil, "POST", "/api/v1/orders", []string{AppHeader, "1", "Origin", "https://evil.test"}, 403},
		{"a sibling subdomain", owner, nil, "POST", "/api/v1/orders", []string{AppHeader, "1", "Sec-Fetch-Site", "same-site"}, 403},
		{"own origin", owner, nil, "POST", "/api/v1/orders", []string{AppHeader, "1", "Origin", "https://example.com"}, 204},
		{"a key does not become a person", owner, nil, "GET", "/api/v1/orders", []string{AppHeader, "1", "Authorization", "Bearer good"}, 403},
		{"app operation", owner, nil, "POST", "/api/v1/orders/close", []string{AppHeader, "1"}, 204},
		{"app operation without the scope", staff, nil, "POST", "/api/v1/orders/close", []string{AppHeader, "1"}, 403},
		{"app operation with a key", owner, nil, "POST", "/api/v1/orders/close", []string{AppHeader, "1", "Authorization", "Bearer good"}, 403},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mux, _ := personRegistry(c.person, c.err)
			if w := appCall(mux, c.method, c.path, c.headers...); w.Code != c.want {
				t.Errorf("got %d want %d: %s", w.Code, c.want, w.Body.String())
			}
		})
	}
}

func TestAppWriteIsAuditedAsThePerson(t *testing.T) {
	mux, audits := personRegistry(&Person{ID: 8, Name: "Bia", Scopes: []string{"orders:write"}}, nil)
	appCall(mux, "POST", "/api/v1/orders", AppHeader, "1")
	if len(*audits) != 1 {
		t.Fatalf("audits = %v", *audits)
	}
	if d := (*audits)[0]; d["person"] != int64(8) || d["api_key"] != nil {
		t.Errorf("audit = %v", d)
	}
}

func TestMe(t *testing.T) {
	mux, _ := personRegistry(&Person{ID: 7, Name: "Ana"}, nil)
	w := appCall(mux, "GET", "/api/v1/me", AppHeader, "1")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"scopes":[]`) || !strings.Contains(w.Body.String(), `"name":"Ana"`) {
		t.Errorf("me = %d %s", w.Code, w.Body.String())
	}
}
