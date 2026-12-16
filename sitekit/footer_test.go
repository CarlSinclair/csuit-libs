package sitekit

import (
	"html/template"
	"strings"
	"testing"
)

func TestSuiteLineLinksBrandInEveryLanguage(t *testing.T) {
	for _, l := range Languages() {
		got := string(SuiteLine(l, "gamma", "Acme", "https://acme.test/"))
		if !strings.Contains(got, `>Acme</a>`) || !strings.Contains(got, "utm_source=gamma") || !strings.Contains(got, "utm_medium=referral") {
			t.Fatalf("%s: %s", l, got)
		}
		if strings.Contains(got, "{suite}") {
			t.Fatalf("%s left the placeholder: %s", l, got)
		}
		if MadeWith(l) == "" || MadeBy(l) == "" {
			t.Fatalf("%s missing signature words", l)
		}
	}
}

func TestRegionalCodesFallBackToLanguage(t *testing.T) {
	if MadeWith("pt-BR") != "Feito com" || MadeWith("xx") != "Made with" {
		t.Fatal("regional fallback broken")
	}
}

func TestFuncMapFooterHelpers(t *testing.T) {
	fm := FuncMap("CSuit", "https://csuit.top")
	for _, name := range []string{"siteSignature", "siteCredits", "suiteFamily"} {
		if fm[name] == nil {
			t.Fatalf("FuncMap missing %s", name)
		}
	}
	sig := fm["siteSignature"].(func(string, string, string) template.HTML)("pt", "cshop", "CShop")
	if !strings.Contains(string(sig), "CShop") || !strings.Contains(string(sig), "Feito com") || !strings.Contains(string(sig), "Parte da") {
		t.Fatalf("signature: %s", sig)
	}
	cr := fm["siteCredits"].(func(string, string) template.HTML)("en", "cskill")
	if strings.Contains(string(cr), "&copy;") || !strings.Contains(string(cr), "Part of the") {
		t.Fatalf("credits: %s", cr)
	}
}
