package userkit

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type memStore struct {
	users map[int64]User
	next  int64
}

func (m *memStore) List(ctx context.Context, q ListQuery) ([]User, int, error) {
	out := []User{}
	for i := int64(1); i < m.next; i++ {
		if u, ok := m.users[i]; ok {
			out = append(out, u)
		}
	}
	return out, len(out), nil
}
func (m *memStore) Get(ctx context.Context, id int64) (User, error) {
	u, ok := m.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}
func (m *memStore) Create(ctx context.Context, r *http.Request, n NewUser) (User, Credential, error) {
	for _, u := range m.users {
		if u.Email == n.Email {
			return User{}, Credential{}, ErrEmailUsed
		}
	}
	m.next++
	u := User{ID: m.next - 1, Name: n.Name, Email: n.Email, Role: n.Role, Pages: n.Pages}
	m.users[u.ID] = u
	return u, Credential{Emailed: true}, nil
}
func (m *memStore) Update(ctx context.Context, id int64, p Patch) error {
	u := m.users[id]
	if p.Role != nil {
		u.Role = *p.Role
	}
	if p.Disabled != nil {
		u.Disabled = *p.Disabled
	}
	if p.Pages != nil {
		u.Pages = *p.Pages
	}
	m.users[id] = u
	return nil
}
func (m *memStore) Reset(ctx context.Context, r *http.Request, id int64, pw string) (Credential, error) {
	return Credential{Link: "http://x/l"}, nil
}
func (m *memStore) Delete(ctx context.Context, id int64) error { delete(m.users, id); return nil }
func (m *memStore) CountAdmins(ctx context.Context, ex int64) (int, error) {
	n := 0
	for _, u := range m.users {
		if u.ID != ex && u.Role == "admin" && !u.Disabled {
			n++
		}
	}
	return n, nil
}

func newTestMount(pages bool) (Mount, *memStore) {
	st := &memStore{users: map[int64]User{1: {ID: 1, Email: "a@x.com", Role: "admin"}}, next: 2}
	cfg := Config{Product: "t", Roles: []Role{{"admin", true}, {"staff", false}}, Store: st}
	if pages {
		cfg.Pages = []Page{{"products"}, {"pos"}}
		cfg.DefaultPages = []string{"products"}
	}
	return Mount{Svc: New(cfg), Actor: func(r *http.Request) (Actor, bool) { return Actor{ID: 1, Email: "a@x.com"}, true }}, st
}

func call(h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var b bytes.Buffer
	if body != nil {
		json.NewEncoder(&b).Encode(body)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(method, path, &b))
	return rr
}

func TestRulesAndAPI(t *testing.T) {
	m, st := newTestMount(true)
	h := m.Handler()
	if rr := call(h, "POST", "/", map[string]any{"email": "bad"}); rr.Code != 400 {
		t.Fatalf("bad email: %d", rr.Code)
	}
	rr := call(h, "POST", "/", map[string]any{"email": "S@x.com", "role": "staff", "password": "Long-enough-pw1"})
	if rr.Code != 201 || !strings.Contains(rr.Body.String(), `"pages":["products"]`) {
		t.Fatalf("create: %d %s", rr.Code, rr.Body.String())
	}
	if rr := call(h, "POST", "/", map[string]any{"email": "s@x.com", "password": "Long-enough-pw1"}); rr.Code != 409 {
		t.Fatalf("dup: %d", rr.Code)
	}
	if rr := call(h, "PATCH", "/2", map[string]any{"pages": []string{"nope"}}); rr.Code != 400 {
		t.Fatalf("pages: %d", rr.Code)
	}
	if rr := call(h, "PATCH", "/2", map[string]any{"pages": []string{"pos"}}); rr.Code != 200 || st.users[2].Pages[0] != "pos" {
		t.Fatalf("set pages: %d", rr.Code)
	}
	if rr := call(h, "DELETE", "/1", nil); rr.Code != 409 || !strings.Contains(rr.Body.String(), "self_delete") {
		t.Fatalf("self delete: %d %s", rr.Code, rr.Body.String())
	}
	if rr := call(h, "PATCH", "/1", map[string]any{"role": "staff"}); rr.Code != 409 {
		t.Fatalf("self demote: %d", rr.Code)
	}
	call(h, "PATCH", "/2", map[string]any{"role": "admin"})
	m.Actor = func(r *http.Request) (Actor, bool) { return Actor{ID: 2, Email: "s@x.com"}, true }
	h = m.Handler()
	call(h, "PATCH", "/1", map[string]any{"disabled": true})
	if rr := call(h, "DELETE", "/1", nil); rr.Code != 204 {
		t.Fatalf("delete disabled admin: %d", rr.Code)
	}
	if rr := call(h, "POST", "/1/reset", nil); rr.Code != 404 {
		t.Fatalf("reset gone: %d", rr.Code)
	}
	if rr := call(h, "GET", "/meta", nil); !strings.Contains(rr.Body.String(), `"pages":["products","pos"]`) {
		t.Fatalf("meta: %s", rr.Body.String())
	}
}

func TestNoPagesSpecIgnoresPages(t *testing.T) {
	m, _ := newTestMount(false)
	rr := call(m.Handler(), "POST", "/", map[string]any{"email": "q@x.com", "role": "staff", "pages": []string{"x"}, "password": "Long-enough-pw1"})
	if rr.Code != 201 || strings.Contains(rr.Body.String(), "pages") {
		t.Fatalf("pages leaked: %d %s", rr.Code, rr.Body.String())
	}
}

func TestPasswordValidation(t *testing.T) {
	m, st := newTestMount(false)
	if rr := call(m.Handler(), "POST", "/", map[string]any{"email": "w@x.com", "password": "short"}); rr.Code != 400 {
		t.Fatalf("weak: %d", rr.Code)
	}
	if rr := call(m.Handler(), "POST", "/", map[string]any{"email": "w@x.com", "password": "Long-enough-pw1"}); rr.Code != 201 || len(st.users) != 2 {
		t.Fatalf("ok: %d", rr.Code)
	}
}
