package tourkit

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type fakeStore struct {
	uid  int64
	ok   bool
	err  error
	last string
	mask int64
}

func (f *fakeStore) UserID(*http.Request) (int64, bool) { return f.uid, f.ok }
func (f *fakeStore) Set(u, m int64) error               { f.last, f.mask = "set", m; return f.err }
func (f *fakeStore) Enable(u, m int64) error            { f.last, f.mask = "enable", m; return f.err }
func (f *fakeStore) Disable(u, m int64) error           { f.last, f.mask = "disable", m; return f.err }
func (f *fakeStore) Mask(u int64) (int64, error)        { return 0, f.err }

func post(h http.HandlerFunc, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/tour", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h(rr, req)
	return rr
}

func TestHandlerActions(t *testing.T) {
	f := &fakeStore{uid: 7, ok: true}
	h := Handler(HandlerOptions{Store: f})
	cases := []struct {
		form url.Values
		code int
		op   string
	}{
		{url.Values{"action": {"replay"}, "bit": {"all"}}, 200, "set"},
		{url.Values{"action": {"replay"}, "bit": {"0"}}, 200, "enable"},
		{url.Values{"action": {"done"}, "bit": {"0"}}, 200, "disable"},
		{url.Values{"action": {"toggle"}, "enabled": {"1"}}, 200, "set"},
		{url.Values{"action": {"done"}, "bit": {"999"}}, 400, ""},
		{url.Values{"action": {"nope"}}, 400, ""},
	}
	for _, c := range cases {
		f.last = ""
		rr := post(h, c.form)
		if rr.Code != c.code || f.last != c.op {
			t.Fatalf("%v: code=%d op=%q", c.form, rr.Code, f.last)
		}
	}
}

func TestHandlerAuthMethodAndStoreFailure(t *testing.T) {
	f := &fakeStore{ok: false}
	h := Handler(HandlerOptions{Store: f, ErrorKey: "failed"})
	if rr := post(h, url.Values{"action": {"done"}, "bit": {"0"}}); rr.Code != 401 || !strings.Contains(rr.Body.String(), "failed") {
		t.Fatalf("unauth: %d %s", rr.Code, rr.Body.String())
	}
	f.ok, f.uid, f.err = true, 1, errors.New("db down")
	if rr := post(h, url.Values{"action": {"done"}, "bit": {"0"}}); rr.Code != 500 {
		t.Fatalf("store failure must be 500, got %d", rr.Code)
	}
	rr := httptest.NewRecorder()
	h(rr, httptest.NewRequest(http.MethodGet, "/api/tour", nil))
	if rr.Code != 405 {
		t.Fatalf("get: %d", rr.Code)
	}
}
