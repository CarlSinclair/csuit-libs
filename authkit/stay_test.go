package authkit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStaySelectListsEveryOption(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	out := string(StaySelect(r, func(k string) string { return "T:" + k }))
	for _, o := range StayOptions {
		if !strings.Contains(out, `value="`+o.Key+`"`) || !strings.Contains(out, "T:stay_"+o.Key) {
			t.Fatalf("option %s missing: %s", o.Key, out)
		}
	}
	if !strings.Contains(out, "T:stay_label") {
		t.Fatalf("label missing")
	}
}

func TestStayStringsCoverEveryLanguage(t *testing.T) {
	for _, l := range []string{"ar", "en", "es", "fr", "it", "ja", "ko", "pt", "pt-br", "ru", "zh", "xx"} {
		m := StayStrings(l)
		for _, k := range []string{"stay_label", "stay_1d", "stay_7d", "stay_30d", "stay_90d", "stay_365d"} {
			if m[k] == "" {
				t.Fatalf("%s missing %s", l, k)
			}
		}
	}
}

func TestStayChoiceSetsCookieLifetime(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("X-Stay", "90d")
	w := httptest.NewRecorder()
	ttl, ok := StayCookieTTL(w, r)
	if !ok || ttl != 90*24*3600*1e9 {
		t.Fatalf("ttl %v ok %v", ttl, ok)
	}
	var remembered bool
	for _, c := range w.Result().Cookies() {
		if c.Name == StayCookieName && c.Value == "90d" {
			remembered = true
		}
	}
	if !remembered {
		t.Fatal("choice not remembered")
	}
	if _, ok := StayCookieTTL(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil)); ok {
		t.Fatal("no choice must report not ok")
	}
	_ = http.StatusOK
}

func TestStayRememberReadsHeaderQueryAndForm(t *testing.T) {
	cases := map[string]func() *http.Request{
		"header": func() *http.Request {
			r := httptest.NewRequest("POST", "/login", nil)
			r.Header.Set("X-Stay", "90d")
			return r
		},
		"query": func() *http.Request { return httptest.NewRequest("GET", "/sso?stay=90d", nil) },
		"form": func() *http.Request {
			r := httptest.NewRequest("POST", "/login", strings.NewReader("stay=90d"))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			return r
		},
	}
	for name, mk := range cases {
		w := httptest.NewRecorder()
		StayRemember(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(w, mk())
		found := false
		for _, c := range w.Result().Cookies() {
			if c.Name == StayCookieName && c.MaxAge > 0 {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: stay_for cookie not set", name)
		}
	}
}

func TestStayCookieTTLNilRequest(t *testing.T) {
	if ttl, ok := StayCookieTTL(httptest.NewRecorder(), nil); ok || ttl != 0 {
		t.Fatalf("nil request: want no choice, got %v %v", ttl, ok)
	}
}
