package tenantmail

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTextFallbackAndVars(t *testing.T) {
	if got := Text("pt-BR", "email_changed.body", map[string]string{"brand": "X", "email": "a@b.co"}); !strings.Contains(got, "a@b.co") || !strings.Contains(got, "X") {
		t.Fatalf("vars not replaced: %q", got)
	}
	if Text("xx", "signin.title", map[string]string{"brand": "X"}) != "Sign in to X" {
		t.Fatal("unknown language must fall back to English")
	}
}

func TestLangFromRequest(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Language", "de-DE,pt-BR;q=0.8,en;q=0.5")
	if LangFromRequest(r) != "pt" {
		t.Fatalf("got %s", LangFromRequest(r))
	}
	r.Header.Set("X-CS-Lang", "en")
	if LangFromRequest(r) != "en" {
		t.Fatal("explicit header must win")
	}
}

func TestCatalogsMatchKeys(t *testing.T) {
	catOnce.Do(loadCatalogs)
	for lang, m := range catalogs {
		if len(m) != len(catalogs["en"]) {
			t.Fatalf("%s has %d keys, en has %d", lang, len(m), len(catalogs["en"]))
		}
	}
}
