package i18nkit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeRes struct{}

func (fakeRes) AcceptedLanguage(raw string) string {
	for _, l := range []string{"pt", "en", "ja"} {
		if len(raw) >= 2 && raw[:2] == l {
			return l
		}
	}
	return ""
}

func (fakeRes) LocationLanguage(cc, region string) string {
	if cc == "JP" {
		return "ja"
	}
	return ""
}

type httptestReq struct{ *http.Request }

func TestRequestLanguageChain(t *testing.T) {
	req := func(url string, hdr map[string]string) *httptestReq {
		r := httptest.NewRequest("GET", url, nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		return &httptestReq{r}
	}
	cases := []struct {
		name, url, pref, want string
		hdr                   map[string]string
	}{
		{"query wins", "/?lang=ja", "pt", "ja", map[string]string{"Accept-Language": "en"}},
		{"user pref beats header", "/", "pt", "pt", map[string]string{"Accept-Language": "en"}},
		{"header beats country", "/", "", "en", map[string]string{"Accept-Language": "en", "CF-IPCountry": "JP"}},
		{"country when no header", "/", "", "ja", map[string]string{"CF-IPCountry": "JP"}},
		{"english last", "/", "", "en", nil},
		{"bad query falls through", "/?lang=xx", "", "pt", map[string]string{"Accept-Language": "pt-BR"}},
	}
	for _, c := range cases {
		if got := RequestLanguage(req(c.url, c.hdr).Request, c.pref, fakeRes{}); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestAcceptedLanguageRegionalVariant(t *testing.T) {
	k := &Kit{AvailableLanguages: []string{"en", "pt-br"}}
	for raw, want := range map[string]string{"pt": "pt-br", "pt-PT": "pt-br", "pt_BR": "pt-br", "fr,en": "en", "de": ""} {
		if g := k.acceptedFrom(raw); g != want {
			t.Fatalf("%q: got %q want %q", raw, g, want)
		}
	}
}
